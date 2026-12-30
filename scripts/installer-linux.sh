#!/usr/bin/env bash
# Tekno LLM Router — Linux kurulum paketleri (.deb ve .rpm).
#
# Girdi : dist/tekno-llm-router-<v>-<paket>-linux-<amd64|arm64>.tar.gz
#         (scripts/package.sh çıktısı; burada okunur, değiştirilmez)
# Çıktı : dist/tekno-llm-router-<paket>_<v>_<amd64|arm64>.deb
#         dist/tekno-llm-router-<paket>-<v>-1.<x86_64|aarch64>.rpm
# Paket türü (edition) başına ayrı paket çıkar: desktop-cli, desktop, cli.
# Paket yöneticileri seçim ekranı göstermediği için üçü birbirini dışlar.
#
# Kullanım : scripts/installer-linux.sh [deb] [rpm]      (varsayılan: ikisi)
# Ortam    : EDITIONS="desktop-cli cli"  yalnızca bu türleri üretir
#            TEKNO_PKG_TOOLS=<dizin>     araç dizini (PATH'te yoksa buradan aranır)
# dist/SHA256SUMS.txt dosyasına DOKUNULMAZ.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"
umask 022
shopt -u patsub_replacement 2>/dev/null || true

VERSION=$(tr -d '[:space:]' < VERSION)
[ -n "$VERSION" ] || { echo "HATA: VERSION boş." >&2; exit 1; }
# deb ve rpm sürümünde '-' kullanılamaz/anlamlıdır; ön sürüm eki '~' ile yazılır.
PKGVER=${VERSION//-/\~}
EDITIONS=${EDITIONS:-"desktop-cli desktop cli"}
FORMATS=${*:-"deb rpm"}
for f in $FORMATS; do
  case "$f" in deb|rpm) ;; *) echo "HATA: bilinmeyen biçim '$f' (deb|rpm)" >&2; exit 2 ;; esac
done
NAME=tekno-llm-router
MAINTAINER="tekinaltun2025 <tekinaltun2025@users.noreply.github.com>"
TPL="$ROOT/packaging/linux"

# ---------------------------------------------------------------- araçlar
find_tool() { # <ad> -> yol (PATH, $TEKNO_PKG_TOOLS, ~/.local/opt/tekno-pkg-tools/bin)
  if command -v "$1" >/dev/null 2>&1; then command -v "$1"; return 0; fi
  for d in "${TEKNO_PKG_TOOLS:-}" "$HOME/.local/opt/tekno-pkg-tools/bin"; do
    if [ -n "$d" ] && [ -x "$d/$1" ]; then echo "$d/$1"; return 0; fi
  done
  return 1
}
need() { # <ad> -> yolu bulur ya da açıklayıcı hatayla çıkar
  find_tool "$1" || { echo "HATA: '$1' bulunamadı (PATH, \$TEKNO_PKG_TOOLS, ~/.local/opt/tekno-pkg-tools/bin)." >&2; exit 1; }
}
for f in $FORMATS; do
  case "$f" in
    deb) DPKG_DEB=$(need dpkg-deb); need fakeroot >/dev/null; MD5SUM=$(need md5sum) ;;
    rpm) RPMBUILD=$(need rpmbuild) ;;
  esac
done
GZIP=$(need gzip)

TMP=$(mktemp -d "${TMPDIR:-/tmp}/tekno-installer-linux.XXXXXX")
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

edition_label() {
  case "$1" in
    desktop-cli) echo "Desktop + CLI" ;;
    desktop) echo "Desktop" ;;
    cli) echo "CLI" ;;
  esac
}
start_hint() {
  case "$1" in
    desktop-cli) echo "To start: run 'llm-router', then open http://127.0.0.1:8788 in a browser, or run 'llm-router tui' for the terminal UI." ;;
    desktop) echo "To start: run 'llm-router', then open http://127.0.0.1:8788 in a browser." ;;
    cli) echo "To start: run 'llm-router' (in another terminal or in the background), then 'llm-router tui'." ;;
  esac
}
# set_reset_hint: tarayıcı türlerinde parola sıfırlama notunu RESET_HINT'e (sonunda satır sonuyla)
# koyar, cli'de boş bırakır. ($(...) sondaki satır sonunu yuttuğundan global değişken kullanılır.)
RESET_HINT=
set_reset_hint() {
  case "$1" in
    cli) RESET_HINT= ;;
    *) RESET_HINT="You choose the admin password in the browser on first run. Forgot it? Run \"Tekno LLM Router: reset admin password\" from the menu, or 'llm-router --reset-admin'."$'\n' ;;
  esac
}
long_desc() { # düz paragraflar (deb için sonra biçimlendirilir)
  cat <<EOF
Tekno LLM Router gives every AI application on your machine one local API
endpoint. It routes requests to many LLM providers through named route
groups, tracks real cost and enforces limits. It listens on 127.0.0.1 only.

$(case "$1" in
  desktop-cli) printf '%s\n' "This edition includes the browser admin UI and the terminal UI / CLI" "(llm-router tui, llm-router status)." ;;
  desktop) echo "This edition includes the browser admin UI. It has no terminal UI / CLI." ;;
  cli) printf '%s\n' "This edition includes the terminal UI / CLI (llm-router tui, llm-router" "status). It has no browser admin UI." ;;
esac)

Also installed: llm-router-connect (client connection helper) and claude-bridge
(Claude Code subscription bridge). Optional systemd user services are shipped
but never enabled automatically; user data is never touched.
EOF
}

# stage_root <paket> <arch> <hedef-dizin> : arşivi açar, paket ağacını kurar.
stage_root() {
  local ed=$1 arch=$2 root=$3 arc src label pkg doc
  label="$ed-linux-$arch"
  arc="dist/$NAME-$VERSION-$label.tar.gz"
  [ -f "$arc" ] || { echo "HATA: girdi arşivi yok: $arc" >&2; exit 1; }
  src="$TMP/src-$label"
  if [ ! -d "$src" ]; then
    mkdir -p "$src"
    tar -C "$src" -xzf "$arc"
  fi
  src="$src/$NAME-$VERSION-$label"
  [ -x "$src/llm-router" ] || { echo "HATA: $arc içinde llm-router yok." >&2; exit 1; }
  [ "$(cat "$src/EDITION")" = "$ed" ] || { echo "HATA: $arc EDITION dosyası '$ed' değil." >&2; exit 1; }
  pkg="$NAME-$ed"
  doc="$root/usr/share/doc/$pkg"
  mkdir -p "$root/usr/bin" "$root/usr/share/applications" "$doc/docs" \
    "$root/usr/share/icons/hicolor/64x64/apps" \
    "$root/usr/share/icons/hicolor/256x256/apps" \
    "$root/usr/share/icons/hicolor/512x512/apps" \
    "$root/usr/lib/systemd/user"

  # İkililer arşivdeki gibi, değiştirilmeden.
  for b in llm-router llm-router-connect claude-bridge; do
    install -m 0755 "$src/$b" "$root/usr/bin/$b"
  done

  # Masaüstü girdileri. Tarayıcı türleri tarayıcıyı, cli türü TUI'yi açar.
  # desktop-cli: sunucu zaten çalışıyorsa ikinci bir süreç başlatılmaz (ikinci süreç
  # cli.token dosyasını ezerdi; bkz. docs/KOD-HARITASI.md "Paket betiği").
  case "$ed" in
    desktop) install -m 0644 "$TPL/app-browser.desktop" "$root/usr/share/applications/tekno-llm-router.desktop" ;;
    desktop-cli)
      install -m 0644 "$TPL/app-browser-cli.desktop" "$root/usr/share/applications/tekno-llm-router.desktop"
      subst "$TPL/app-terminal.desktop" "$root/usr/share/applications/tekno-llm-router-terminal.desktop" \
        "TERMINAL_NAME=Tekno LLM Router (Terminal)"
      chmod 0644 "$root/usr/share/applications/tekno-llm-router-terminal.desktop"
      ;;
    cli)
      subst "$TPL/app-terminal.desktop" "$root/usr/share/applications/tekno-llm-router.desktop" \
        "TERMINAL_NAME=Tekno LLM Router"
      chmod 0644 "$root/usr/share/applications/tekno-llm-router.desktop"
      ;;
  esac

  # Tarayıcı türlerinde parola sıfırlama kısayolu: menü girdisi + küçük betik (terminalde açılır).
  case "$ed" in
    desktop|desktop-cli)
      mkdir -p "$root/usr/share/tekno-llm-router"
      install -m 0755 "$TPL/reset-admin.sh" "$root/usr/share/tekno-llm-router/reset-admin.sh"
      install -m 0644 "$TPL/app-reset.desktop" "$root/usr/share/applications/tekno-llm-router-reset-admin.desktop"
      ;;
  esac

  # Simgeler: 256 arşivden, 64 ve 512 depodaki kaynaklardan.
  install -m 0644 "$src/share/icons/hicolor/256x256/apps/tekno-llm-router.png" \
    "$root/usr/share/icons/hicolor/256x256/apps/tekno-llm-router.png"
  install -m 0644 packaging/icons/icon-64.png "$root/usr/share/icons/hicolor/64x64/apps/tekno-llm-router.png"
  install -m 0644 packaging/icons/icon-512.png "$root/usr/share/icons/hicolor/512x512/apps/tekno-llm-router.png"

  # systemd KULLANICI birimleri (etkinleştirilmez). Arşivdeki birimler kaynak alınır;
  # ExecStart kurulu yola, Documentation paket belgesine çevrilir.
  sed -e 's|^ExecStart=.*|ExecStart=/usr/bin/llm-router|' \
      -e "s|^Documentation=.*|Documentation=file:/usr/share/doc/$pkg/README.md|" \
    "$src/systemd/llm-router.service" > "$root/usr/lib/systemd/user/llm-router.service"
  sed -e 's|^ExecStart=.*|ExecStart=/usr/bin/claude-bridge -addr 127.0.0.1:8791|' \
    "$src/systemd/claude-bridge.service" > "$root/usr/lib/systemd/user/llm-router-claude-bridge.service"
  chmod 0644 "$root/usr/lib/systemd/user/"*.service
  grep -q '^ExecStart=/usr/bin/llm-router$' "$root/usr/lib/systemd/user/llm-router.service" \
    || { echo "HATA: llm-router.service ExecStart dönüşümü başarısız." >&2; exit 1; }
  grep -q '^ExecStart=/usr/bin/claude-bridge -addr 127.0.0.1:8791$' "$root/usr/lib/systemd/user/llm-router-claude-bridge.service" \
    || { echo "HATA: claude-bridge servisi ExecStart dönüşümü başarısız." >&2; exit 1; }

  # Belgeler.
  install -m 0644 "$src/README.md" "$src/CHANGELOG.md" "$src/FIRST-RUN.txt" "$doc/"
  install -m 0644 "$src/docs/"*.md "$doc/docs/"
}

# ---------------------------------------------------------------- deb
build_deb() { # <paket> <arch: amd64|arm64>
  local ed=$1 arch=$2 pkg root size lic out recs
  pkg="$NAME-$ed"
  root="$TMP/deb-$ed-$arch"
  stage_root "$ed" "$arch" "$root"

  # copyright (DEP-5): LICENSE metni, boş satırlar " ." ile.
  lic=$(awk 'f{ if(!s && $0==""){next} s=1; print (($0=="") ? " ." : " " $0) } /^Copyright/{f=1}' LICENSE)
  {
    echo "Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/"
    echo "Upstream-Name: Tekno LLM Router"
    echo "Source: https://github.com/tekinaltun2025/Tekno-LLM-Router"
    echo
    echo "Files: *"
    grep -m1 '^Copyright' LICENSE | sed 's/^Copyright (c) /Copyright: /'
    echo "License: MIT"
    printf '%s\n' "$lic"
  } > "$root/usr/share/doc/$pkg/copyright"
  chmod 0644 "$root/usr/share/doc/$pkg/copyright"

  size=$(du -sk "$root" | cut -f1)
  recs=""
  [ "$ed" = cli ] || recs="Recommends: xdg-utils
"
  mkdir -p "$root/DEBIAN"
  # Diğer iki edition'ın GERÇEK adı Conflicts+Replaces'e yazılır: dpkg -i eskisini ancak
  # böyle kendiliğinden kaldırır (Provides'a bağlı sanal ad Conflicts'te olsaydı dpkg -i
  # "conflicting packages" ile dururdu; yalnız apt çözerdi). Sanal ad yalnız Provides'ta.
  local others="" o ld
  for o in desktop-cli desktop cli; do
    [ "$o" = "$ed" ] || others="${others:+$others, }$NAME-$o"
  done
  ld=$(long_desc "$ed" | awk '{ print ($0 == "") ? " ." : " " $0 }')
  subst "$TPL/control.in" "$root/DEBIAN/control" \
    "EDITION=$ed" "DEBVERSION=$PKGVER" "DEBARCH=$arch" "SIZE=$size" \
    "RECOMMENDS=$recs" "EDITION_LABEL=$(edition_label "$ed")" "LONG_DESC=$ld" \
    "OTHERS=$others"
  set_reset_hint "$ed"
  for s in postinst postrm; do
    subst "$TPL/$s.in" "$root/DEBIAN/$s" "EDITION=$ed" "VERSION=$VERSION" \
      "EDITION_LABEL=$(edition_label "$ed")" "START_HINT=$(start_hint "$ed")" \
      "RESET_HINT=$RESET_HINT"
    chmod 0755 "$root/DEBIAN/$s"
  done
  # md5sums: DEBIAN dışındaki her dosya.
  (cd "$root" && find usr -type f -print0 | LC_ALL=C sort -z | xargs -0 "$MD5SUM") > "$root/DEBIAN/md5sums"
  chmod 0644 "$root/DEBIAN/control" "$root/DEBIAN/md5sums"
  find "$root" -type d -exec chmod 0755 {} +

  out="dist/${pkg}_${PKGVER}_${arch}.deb"
  rm -f "$out"
  "$DPKG_DEB" --root-owner-group -Zxz --build "$root" "$out" >/dev/null
  echo "  $out"
}

# ---------------------------------------------------------------- rpm
build_rpm() { # <paket> <arch: amd64|arm64>
  local ed=$1 arch=$2 pkg root rarch top conflicts recs termfile resetfiles other
  pkg="$NAME-$ed"
  case "$arch" in amd64) rarch=x86_64 ;; arm64) rarch=aarch64 ;; esac
  root="$TMP/rpm-root-$ed-$arch"
  top="$TMP/rpm-top-$ed-$arch"
  stage_root "$ed" "$arch" "$root"
  mkdir -p "$root/usr/share/licenses/$pkg" "$top/SPECS" "$top/BUILD" "$top/RPMS"
  install -m 0644 LICENSE "$root/usr/share/licenses/$pkg/LICENSE"
  find "$root" -type d -exec chmod 0755 {} +

  # Edition'lar birbirini dışlar: diğer ikisinin adı Conflicts.
  conflicts=""
  for other in desktop-cli desktop cli; do
    [ "$other" = "$ed" ] || conflicts="${conflicts}Conflicts:      $NAME-$other
"
  done
  recs=""
  [ "$ed" = cli ] || recs="Recommends:     xdg-utils
"
  termfile=""
  [ "$ed" != desktop-cli ] || termfile="/usr/share/applications/tekno-llm-router-terminal.desktop
"
  set_reset_hint "$ed"
  resetfiles=""
  [ "$ed" = cli ] || resetfiles="/usr/share/applications/tekno-llm-router-reset-admin.desktop
%dir /usr/share/tekno-llm-router
%attr(0755,root,root) /usr/share/tekno-llm-router/reset-admin.sh
"
  subst "$TPL/tekno-llm-router.spec.in" "$top/SPECS/$pkg.spec" \
    "EDITION=$ed" "RPMVERSION=$PKGVER" "VERSION=$VERSION" \
    "EDITION_LABEL=$(edition_label "$ed")" "START_HINT=$(start_hint "$ed")" \
    "CONFLICTS=$conflicts" "RECOMMENDS=$recs" "TERMINAL_FILE=$termfile" "RESET_FILES=$resetfiles" "RESET_HINT=$RESET_HINT" \
    "LONG_DESC=$(long_desc "$ed")" "RPMDATE=$(LC_ALL=C date -u '+%a %b %d %Y')"

  # _rpmformat 4: rpm 6 varsayılan olarak v6 biçimi üretir; eski rpm (Fedora/RHEL) okuyamaz.
  "$RPMBUILD" -bb --target "$rarch" \
    --define "_topdir $top" --define "srcroot $root" --define "_rpmformat 4" --define "_buildhost localhost" \
    "$top/SPECS/$pkg.spec" > "$TMP/rpmbuild-$ed-$arch.log" 2>&1 \
    || { cat "$TMP/rpmbuild-$ed-$arch.log" >&2; echo "HATA: rpmbuild başarısız ($ed $rarch)." >&2; exit 1; }
  # rpmbuild uyarıları görünür kalsın.
  grep -i -E 'warning' "$TMP/rpmbuild-$ed-$arch.log" | sed 's/^/  rpmbuild: /' >&2 || true
  rm -f "dist/$pkg-$PKGVER-1.$rarch.rpm"
  cp "$top/RPMS/$rarch/$pkg-$PKGVER-1.$rarch.rpm" "dist/"
  echo "  dist/$pkg-$PKGVER-1.$rarch.rpm"
}

# ---------------------------------------------------------------- ana akış
echo "==> Linux kurulum paketleri ($VERSION)"
for ed in $EDITIONS; do
  for arch in amd64 arm64; do
    for f in $FORMATS; do
      case "$f" in
        deb) build_deb "$ed" "$arch" ;;
        rpm) build_rpm "$ed" "$arch" ;;
      esac
    done
  done
done
