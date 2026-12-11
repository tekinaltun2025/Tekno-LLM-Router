#!/usr/bin/env bash
# Tekno LLM Router — kurulum dosyalarını üretir (Windows setup.exe, Linux .deb/.rpm, macOS .pkg).
#
# Önce paketler hazır olmalı (kurulumlar dist/ içindeki arşivlerden kurulur):
#   ./scripts/package.sh
#   ./scripts/installers.sh            # hepsi
#   ./scripts/installers.sh windows    # yalnız seçilenler: windows linux macos
#
# Araçlar (makensis, xar, mkbom) PATH'te, $TEKNO_PKG_TOOLS'ta ya da
# ~/.local/opt/tekno-pkg-tools/bin altında aranır.
#
# Çıktı: dist/ (SHA256SUMS.txt arşivlerle birlikte kurulum dosyalarını da kapsar)
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"
VERSION=$(cat VERSION)
NAME="tekno-llm-router"

if [ $# -gt 0 ]; then
  TARGETS="$*"
else
  TARGETS="windows linux macos"
fi

for t in $TARGETS; do
  case "$t" in
    windows|linux|macos) ;;
    *) echo "bilinmeyen hedef: $t (windows | linux | macos)" >&2; exit 2 ;;
  esac
  echo "==> Kurulum: $t"
  "./scripts/installer-$t.sh"
done

# Sağlama toplamları: bu sürümün bütün arşivleri ve kurulum dosyaları.
(
  cd dist
  set --
  for f in "$NAME-$VERSION"-*.tar.gz "$NAME-$VERSION"-*.zip "$NAME-$VERSION"-*.exe "$NAME-$VERSION"-*.pkg \
           "$NAME"-*_"$VERSION"_*.deb "$NAME"-*-"$VERSION"-1.*.rpm; do
    [ -f "$f" ] && set -- "$@" "$f"
  done
  sha256sum "$@" > SHA256SUMS.txt
)

echo
ls -lh dist/*"$VERSION"*.exe dist/*"$VERSION"*.pkg dist/*_"$VERSION"_*.deb dist/*-"$VERSION"-1.*.rpm 2>/dev/null || true
echo "SHA256SUMS.txt: $(wc -l < dist/SHA256SUMS.txt) dosya"
