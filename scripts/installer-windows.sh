#!/usr/bin/env bash
# Tekno LLM Router — Windows kurulum programı (.exe) üretir (NSIS).
#
# Girdi : dist/ altındaki yayımlanmış Windows arşivleri (scripts/package.sh çıktısı):
#           tekno-llm-router-<v>-<e>-windows-<mimari>.zip   (e: desktop|cli|desktop-cli,
#           mimari: amd64|arm64) — toplam altı zip. Bu betik onları DEĞİŞTİRMEZ.
# Çıktı : dist/tekno-llm-router-<v>-windows-setup.exe
#         (dist/SHA256SUMS.txt'ye DOKUNULMAZ; özet dosyasını ayrı bir adım günceller.)
#
# Kullanım:
#   ./scripts/installer-windows.sh
#
# makensis aranır: PATH, sonra $TEKNO_PKG_TOOLS (makensis ya da bin/makensis),
# sonra ~/.local/opt/tekno-pkg-tools/bin. Ortam: TEKNO_PKG_TOOLS (isteğe bağlı).
# Tanımlar ve ayrıntı: packaging/windows/installer.nsi
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

VERSION=$(tr -d '[:space:]' < VERSION)
case "$VERSION" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "HATA: VERSION 'x.y.z' biçiminde olmalı (bulunan: '$VERSION')" >&2; exit 1 ;;
esac
NAME="tekno-llm-router"
EDITIONS="desktop cli desktop-cli"
ARCHES="amd64 arm64"
OUT="$ROOT/dist/$NAME-$VERSION-windows-setup.exe"

# ---- makensis
MAKENSIS=""
if command -v makensis >/dev/null 2>&1; then
  MAKENSIS=$(command -v makensis)
else
  for c in "${TEKNO_PKG_TOOLS:-}/makensis" "${TEKNO_PKG_TOOLS:-}/bin/makensis" \
           "$HOME/.local/opt/tekno-pkg-tools/bin/makensis"; do
    case "$c" in /makensis|/bin/makensis) continue ;; esac   # TEKNO_PKG_TOOLS boşsa atla
    if [ -x "$c" ]; then MAKENSIS=$c; break; fi
  done
fi
if [ -z "$MAKENSIS" ]; then
  echo "HATA: makensis bulunamadı. NSIS 3 kurun, PATH'e ekleyin ya da TEKNO_PKG_TOOLS ayarlayın" >&2
  echo "      (aranan: PATH, \$TEKNO_PKG_TOOLS, ~/.local/opt/tekno-pkg-tools/bin)." >&2
  exit 1
fi
command -v unzip >/dev/null 2>&1 || { echo "HATA: unzip bulunamadı" >&2; exit 1; }

# ---- girdi arşivleri
missing=0
for ed in $EDITIONS; do
  for arch in $ARCHES; do
    z="dist/$NAME-$VERSION-$ed-windows-$arch.zip"
    if [ ! -f "$z" ]; then
      echo "HATA: girdi arşivi yok: $z (önce scripts/package.sh)" >&2
      missing=1
    fi
  done
done
[ "$missing" -eq 0 ] || exit 1

# ---- hazırlık dizini (çıkışta silinir)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/tekno-installer-win.XXXXXX")
trap 'rm -rf "$WORK"' EXIT INT TERM
STAGE="$WORK/stage"
mkdir -p "$STAGE"

echo "==> Arşivler açılıyor"
for ed in $EDITIONS; do
  for arch in $ARCHES; do
    z="dist/$NAME-$VERSION-$ed-windows-$arch.zip"
    x="$WORK/x-$ed-$arch"
    mkdir -p "$x" "$STAGE/$ed"
    unzip -q "$z" -d "$x"
    app="$x/$NAME-$VERSION-$ed-windows-$arch/TeknoLLMRouter"
    [ -d "$app" ] || { echo "HATA: $z içinde TeknoLLMRouter/ yok" >&2; exit 1; }
    # Ana baslatici: tarayicili turlerde pencere acmayan exe, cli'de metin arayuzu .bat + yardimci exe.
    main1="Tekno LLM Router.exe"; main2=""
    if [ "$ed" = cli ]; then main1="Tekno LLM Router.bat"; main2="llm-router-launch.exe"; fi
    for f in llm-router.exe llm-router-connect.exe claude-bridge.exe icon.ico EDITION \
             Durdur.bat "$main1" $main2; do
      [ -f "$app/$f" ] || { echo "HATA: $z içinde $f yok" >&2; exit 1; }
    done
    if [ "$(tr -d '[:space:]' < "$app/EDITION")" != "$ed" ]; then
      echo "HATA: $z içindeki EDITION dosyası '$ed' değil" >&2; exit 1
    fi
    mv "$app" "$STAGE/$ed/$arch"
    rm -rf "$x"
  done
done

# NSIS dizgilerinde sorun çıkaracak dosya adı var mı? (alt kabukta exit işe yaramaz, önce bak)
if (cd "$STAGE" && find . -type f -o -type d) | grep -q '[$"`]'; then
  echo "HATA: arşivlerde NSIS için güvenli olmayan dosya adı var" >&2; exit 1
fi

# ---- kaldırma listesi + boyutlar (tüm sürümlerin/mimarilerin birleşimi)
# Kaldırıcı yalnızca bu dosyaları siler (klasörü özyinelemeli silmez).
FILELIST="$WORK/filelist.nsh"
{
  echo "; Betik tarafından üretildi — elle düzenlemeyin."
  echo "!macro RemoveInstalledFiles"
  (cd "$STAGE" && find . -mindepth 3 -type f | sed -E 's#^\./[^/]+/[^/]+/##' | LC_ALL=C sort -u) |
  while IFS= read -r f; do
    printf '  Delete "$INSTDIR\\%s"\n' "$(printf '%s' "$f" | tr '/' '\\')"
  done
  (cd "$STAGE" && find . -mindepth 3 -type d | sed -E 's#^\./[^/]+/[^/]+/##' | LC_ALL=C sort -u -r) |
  while IFS= read -r d; do
    printf '  RMDir "$INSTDIR\\%s"\n' "$(printf '%s' "$d" | tr '/' '\\')"
  done
  echo "!macroend"
  for ed in $EDITIONS; do
    for arch in $ARCHES; do
      kb=$(du -sk --apparent-size "$STAGE/$ed/$arch" | cut -f1)
      echo "!define SIZE_${ed}_${arch} $kb"
    done
  done
} > "$FILELIST"
grep -q 'Delete "$INSTDIR\\llm-router.exe"' "$FILELIST" || { echo "HATA: dosya listesi üretilemedi" >&2; exit 1; }

# ---- telif satırı (LICENSE'tan)
COPYRIGHT=$(grep -m1 '^Copyright' LICENSE | sed 's/[[:space:]]*$//' || true)
[ -n "$COPYRIGHT" ] || COPYRIGHT="tekinaltun2025"

# ---- derle
mkdir -p dist
echo "==> makensis ($MAKENSIS)"
"$MAKENSIS" -WX -V2 \
  -DVERSION="$VERSION" \
  -DSTAGEDIR="$STAGE" \
  -DFILELIST="$FILELIST" \
  -DOUTFILE="$OUT" \
  -DCOPYRIGHT="$COPYRIGHT" \
  -DROOTDIR="$ROOT" \
  packaging/windows/installer.nsi

[ -f "$OUT" ] || { echo "HATA: çıktı oluşmadı: $OUT" >&2; exit 1; }
size=$(stat -c %s "$OUT")
echo "==> Hazır: $OUT ($size bayt, $((size / 1024 / 1024)) MiB)"
