#!/usr/bin/env bash
# Tekno LLM Router — macOS kurulum paketi (.pkg), Linux'ta üretilir.
#
# Girdi : dist/tekno-llm-router-<v>-<paket>-darwin-<amd64|arm64>.tar.gz
#         (scripts/package.sh çıktısı; burada okunur, değiştirilmez)
# Çıktı : dist/tekno-llm-router-<v>-macos.pkg  (tek, evrensel: x86_64 + arm64)
#
# Düz (flat) ürün paketi: dış arşiv xar (sıkıştırmasız); içinde Distribution,
# Resources ve açılmış (expanded) bileşen paketleri (base, desktop-cli, desktop, cli).
# Her bileşen: PackageInfo, Bom (mkbom), Payload (cpio odc + gzip), gerekirse Scripts.
# Paket İMZASIZDIR (Gatekeeper uyarır). dist/SHA256SUMS.txt dosyasına DOKUNULMAZ.
#
# Kullanım : scripts/installer-macos.sh
# Ortam    : TEKNO_PKG_TOOLS=<dizin>  araç dizini (PATH'te yoksa buradan aranır)
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"
umask 022
shopt -u patsub_replacement 2>/dev/null || true

VERSION=$(tr -d '[:space:]' < VERSION)
[ -n "$VERSION" ] || { echo "HATA: VERSION boş." >&2; exit 1; }
NAME=tekno-llm-router
EDITIONS="desktop-cli desktop cli"
PREFIX=io.github.tekinaltun2025.tekno-llm-router   # paket kimlikleri: $PREFIX.<base|desktop-cli|desktop|cli>
APP_ID=io.github.tekinaltun2025.tekno-llm-router   # uygulama kimlikleri: $APP_ID, $APP_ID.terminal
# Go 1.27 darwin ikilileri LC_BUILD_VERSION minos 13.0 ile derlenir (aşağıda doğrulanır).
MINOS=13.0
TPL="$ROOT/packaging/macos"
OUT="dist/$NAME-$VERSION-macos.pkg"

# ---------------------------------------------------------------- araçlar
find_tool() { # <ad> -> yol (PATH, $TEKNO_PKG_TOOLS, ~/.local/opt/tekno-pkg-tools/bin)
  if command -v "$1" >/dev/null 2>&1; then command -v "$1"; return 0; fi
  for d in "${TEKNO_PKG_TOOLS:-}" "$HOME/.local/opt/tekno-pkg-tools/bin"; do
    if [ -n "$d" ] && [ -x "$d/$1" ]; then echo "$d/$1"; return 0; fi
  done
  return 1
}
need() { # <ad> [<ad>...] -> ilk bulunanın yolu ya da açıklayıcı hata
  local t
  for t in "$@"; do find_tool "$t" && return 0; done
  echo "HATA: '$*' bulunamadı (PATH, \$TEKNO_PKG_TOOLS, ~/.local/opt/tekno-pkg-tools/bin)." >&2
  exit 1
}
LIPO=$(need llvm-lipo lipo)
OTOOL=$(find_tool llvm-otool || find_tool otool || true)   # yalnız imza denetimi için, isteğe bağlı
MKBOM=$(need mkbom)
XAR=$(need xar)
FAKEROOT=$(need fakeroot)   # xar arşiv girdilerinde yerel kullanıcı adı yerine root görünsün
CPIO=$(need cpio)
GZIP=$(need gzip)
PYTHON=$(need python3)
"$PYTHON" -I -c 'import PIL' 2>/dev/null \
  || { echo "HATA: python3 için Pillow (PIL) gerekli (AppIcon.icns üretimi)." >&2; exit 1; }

TMP=$(mktemp -d "${TMPDIR:-/tmp}/tekno-installer-macos.XXXXXX")
trap 'rm -rf "$TMP"' EXIT
mkdir -p dist

# ---------------------------------------------------------------- yardımcılar
# subst <şablon> <çıktı> ANAHTAR=değer ... : şablondaki @ANAHTAR@ yerlerini doldurur.
subst() {
  local in=$1 out=$2 content kv
  shift 2
  content=$(cat "$in")
  for kv in "$@"; do content=${content//"@${kv%%=*}@"/${kv#*=}}; done
  printf '%s\n' "$content" > "$out"
}
kbytes() { du -sk "$1" | cut -f1; }

# ---------------------------------------------------------------- girdiler
echo "==> macOS kurulum paketi ($VERSION)"
SRC="$TMP/src"
mkdir -p "$SRC"
for ed in $EDITIONS; do
  for arch in amd64 arm64; do
    arc="dist/$NAME-$VERSION-$ed-darwin-$arch.tar.gz"
    [ -f "$arc" ] || { echo "HATA: girdi arşivi yok: $arc" >&2; exit 1; }
    tar -C "$SRC" -xzf "$arc"
  done
done
sdir() { echo "$SRC/$NAME-$VERSION-$1-darwin-$2"; } # <paket> <arch>

# Yardımcı ikililer her pakette aynı olmalı (tek base bileşeni).
for b in llm-router-connect claude-bridge; do
  for arch in amd64 arm64; do
    ref=$(sha256sum "$(sdir desktop-cli "$arch")/$b" | cut -d' ' -f1)
    for ed in desktop cli; do
      [ "$(sha256sum "$(sdir "$ed" "$arch")/$b" | cut -d' ' -f1)" = "$ref" ] \
        || { echo "HATA: $b ($arch) '$ed' ve 'desktop-cli' arşivlerinde farklı." >&2; exit 1; }
    done
  done
done

# ---------------------------------------------------------------- evrensel ikililer
UNI="$TMP/uni"
mkdir -p "$UNI/desktop-cli" "$UNI/desktop" "$UNI/cli" "$UNI/tools"
lipo_merge() { # <amd64-dosya> <arm64-dosya> <çıktı> : birleştirir ve doğrular
  local a=$1 b=$2 out=$3 info
  "$LIPO" -create "$a" "$b" -output "$out"
  chmod 755 "$out"
  info=$("$LIPO" -info "$out")
  case "$info" in
    *x86_64*arm64*|*arm64*x86_64*) ;;
    *) echo "HATA: evrensel değil: $out ($info)" >&2; exit 1 ;;
  esac
  # arm64 dilimi birleştirmeden sonra bayt bayt aynı kalmalı (Go'nun ad-hoc imzası dilimin içindedir).
  "$LIPO" "$out" -thin arm64 -output "$TMP/slice.arm64"
  cmp -s "$TMP/slice.arm64" "$b" || { echo "HATA: arm64 dilimi değişti: $out" >&2; exit 1; }
  if [ -n "$OTOOL" ]; then
    "$OTOOL" -l "$TMP/slice.arm64" | grep -q LC_CODE_SIGNATURE \
      || { echo "HATA: arm64 diliminde LC_CODE_SIGNATURE yok: $out" >&2; exit 1; }
    # minos denetimi (her iki dilim): MINOS'tan yeni bir macOS isterse paket yanlış söz vermiş olur.
    "$LIPO" "$out" -thin x86_64 -output "$TMP/slice.x86_64"
    for sl in "$TMP/slice.arm64" "$TMP/slice.x86_64"; do
      "$OTOOL" -l "$sl" | awk '/minos/ { found = 1; if ($2 + 0 > '"$MINOS"') bad = 1 } END { exit (bad || !found) }' \
        || { echo "HATA: $out, $MINOS'tan yeni bir macOS gerektiriyor ya da minos okunamadı; MINOS'u güncelleyin." >&2; exit 1; }
    done
    rm -f "$TMP/slice.x86_64"
  fi
  rm -f "$TMP/slice.arm64"
}
for ed in $EDITIONS; do
  lipo_merge "$(sdir "$ed" amd64)/llm-router" "$(sdir "$ed" arm64)/llm-router" "$UNI/$ed/llm-router"
done
for b in llm-router-connect claude-bridge; do
  lipo_merge "$(sdir desktop-cli amd64)/$b" "$(sdir desktop-cli arm64)/$b" "$UNI/tools/$b"
done

# ---------------------------------------------------------------- simge (AppIcon.icns)
ICNS="$TMP/AppIcon.icns"
"$PYTHON" -I - "$ROOT/packaging/icons/icon-512.png" "$ICNS" <<'PY'
import sys
from PIL import Image
Image.open(sys.argv[1]).convert("RGBA").save(sys.argv[2], format="ICNS")
PY
[ -s "$ICNS" ] || { echo "HATA: AppIcon.icns üretilemedi." >&2; exit 1; }

# ---------------------------------------------------------------- bileşenler
LIBREL=usr/local/lib/tekno-llm-router
PKG="$TMP/prod"
mkdir -p "$PKG"

# stage_dirs <kök> : üst dizinler (pkgbuild'in yaptığı gibi) 0755; /Applications 0775.
stage_dirs() {
  find "$1" -type d -exec chmod 0755 {} +
  [ ! -d "$1/Applications" ] || chmod 0775 "$1/Applications"
}

# make_app <kök> <görünen ad> <paket kimliği> <çalıştırılabilir ad> <başlatıcı> [<command dosyası> <Resources içindeki adı>]
make_app() {
  local root=$1 name=$2 id=$3 exe=$4 launcher=$5 cmdfile=${6:-} cmdname=${7:-} app
  app="$root/Applications/$name.app/Contents"
  mkdir -p "$app/MacOS" "$app/Resources"
  subst "$TPL/Info.plist.in" "$app/Info.plist" "EXEC=$exe" "BUNDLE_ID=$id" "NAME=$name" \
    "VERSION=$VERSION" "MINOS=$MINOS"
  chmod 0644 "$app/Info.plist"
  install -m 0755 "$launcher" "$app/MacOS/$exe"
  install -m 0644 "$ICNS" "$app/Resources/AppIcon.icns"
  if [ -n "$cmdfile" ]; then install -m 0755 "$cmdfile" "$app/Resources/$cmdname"; fi
}

# build_component <ad> <kök> <betik dizini | ""> : <ad>.pkg bileşenini $PKG altına yazar.
build_component() {
  local name=$1 root=$2 scripts=$3 comp files kb scriptxml=""
  comp="$PKG/$name.pkg"
  mkdir -p "$comp"
  stage_dirs "$root"
  # Payload: odc cpio, sahip root:admin (0:80), gzip.
  (cd "$root" && find . | LC_ALL=C sort | "$CPIO" -o --format odc --owner 0:80 --quiet) | "$GZIP" -9n > "$comp/Payload"
  "$MKBOM" -u 0 -g 80 "$root" "$comp/Bom"
  if [ -n "$scripts" ]; then
    chmod 0755 "$scripts"/*
    (cd "$scripts" && find . | LC_ALL=C sort | "$CPIO" -o --format odc --owner 0:80 --quiet) | "$GZIP" -9n > "$comp/Scripts"
    scriptxml='    <scripts>
        <preinstall file="./preinstall"/>
    </scripts>
'
  fi
  files=$(cd "$root" && find . | wc -l | tr -d ' ')
  kb=$(kbytes "$root")
  subst "$TPL/PackageInfo.in" "$comp/PackageInfo" "ID=$PREFIX.$name" "VERSION=$VERSION" \
    "FILES=$files" "KBYTES=$kb" "SCRIPTS=$scriptxml"
  echo "$kb" > "$TMP/kb-$name"
}

# --- base: yardımcı araçlar, belgeler, kaldırma betiği
R="$TMP/root-base"
mkdir -p "$R/$LIBREL" "$R/usr/local/bin"
install -m 0755 "$UNI/tools/llm-router-connect" "$UNI/tools/claude-bridge" "$R/$LIBREL/"
D=$(sdir desktop-cli arm64)
install -m 0644 "$D/README.md" "$D/CHANGELOG.md" "$R/$LIBREL/"
install -m 0644 LICENSE "$R/$LIBREL/LICENSE"
install -m 0755 "$TPL/uninstall.sh" "$R/$LIBREL/uninstall.sh"
ln -s ../lib/tekno-llm-router/llm-router-connect "$R/usr/local/bin/llm-router-connect"
ln -s ../lib/tekno-llm-router/claude-bridge "$R/usr/local/bin/claude-bridge"
build_component base "$R" ""

# --- paket türleri
for ed in $EDITIONS; do
  R="$TMP/root-$ed"
  mkdir -p "$R/$LIBREL" "$R/usr/local/bin"
  install -m 0755 "$UNI/$ed/llm-router" "$R/$LIBREL/llm-router"
  D=$(sdir "$ed" arm64)
  install -m 0644 "$D/EDITION" "$D/FIRST-RUN.txt" "$R/$LIBREL/"
  [ "$(cat "$R/$LIBREL/EDITION")" = "$ed" ] || { echo "HATA: $ed arşivinin EDITION dosyası uyuşmuyor." >&2; exit 1; }
  ln -s ../lib/tekno-llm-router/llm-router "$R/usr/local/bin/llm-router"
  case "$ed" in
    desktop|desktop-cli)
      make_app "$R" "Tekno LLM Router" "$APP_ID" tekno-llm-router "$TPL/app-browser.sh"
      # Parola sıfırlama: sunucu çıktısı atıldığı için ilk parola görülmez; bu uygulama yenisini üretir.
      make_app "$R" "Tekno LLM Router Reset Password" "$APP_ID.reset-password" tekno-llm-router-reset-password \
        "$TPL/app-reset.sh" "$TPL/reset-password.command" tekno-llm-router-reset-password.command ;;
  esac
  case "$ed" in
    cli|desktop-cli)
      make_app "$R" "Tekno LLM Router Terminal" "$APP_ID.terminal" tekno-llm-router-terminal \
        "$TPL/app-terminal.sh" "$TPL/terminal.command" tekno-llm-router-terminal.command ;;
  esac
  S="$TMP/scripts-$ed"
  mkdir -p "$S"
  subst "$TPL/preinstall.in" "$S/preinstall" "EDITION=$ed"
  build_component "$ed" "$R" "$S"
done

# ---------------------------------------------------------------- ürün (Distribution + Resources)
cp -R "$TPL/Resources" "$PKG/Resources"
for l in en tr; do
  subst "$PKG/Resources/$l.lproj/welcome.html" "$PKG/Resources/$l.lproj/welcome.html" "VERSION=$VERSION"
done
install -m 0644 LICENSE "$PKG/Resources/LICENSE"
subst "$TPL/Distribution.in" "$PKG/Distribution" "MINOS=$MINOS" "VERSION=$VERSION" "PREFIX=$PREFIX" \
  "KB_BASE=$(cat "$TMP/kb-base")" "KB_DESKTOP_CLI=$(cat "$TMP/kb-desktop-cli")" \
  "KB_DESKTOP=$(cat "$TMP/kb-desktop")" "KB_CLI=$(cat "$TMP/kb-cli")"

# Dış arşiv: xar, sıkıştırmasız.
rm -f "$OUT"
(cd "$PKG" && "$FAKEROOT" "$XAR" --compression none -cf "$ROOT/$OUT" Distribution Resources base.pkg desktop-cli.pkg desktop.pkg cli.pkg)
echo "  $OUT"
