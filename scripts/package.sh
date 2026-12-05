#!/usr/bin/env bash
# Tekno LLM Router — çok platformlu paket üretir (Windows, Linux, macOS).
#
# Kullanım:
#   ./scripts/package.sh              # sürümü VERSION dosyasından okur
#   ./scripts/package.sh 0.2.0        # belirtilen sürümle derler
#
# Çıktı: dist/
#   tekno-llm-router-<v>-windows-amd64.zip    (portable uygulama, kurulum gerekmez)
#   tekno-llm-router-<v>-linux-amd64.tar.gz   (portable uygulama + kurulum betiği)
#   tekno-llm-router-<v>-linux-arm64.tar.gz
#   tekno-llm-router-<v>-darwin-amd64.tar.gz
#   tekno-llm-router-<v>-darwin-arm64.tar.gz
#   tekno-llm-router-<v>-all-platforms.zip
#   SHA256SUMS.txt
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

if [ $# -ge 1 ]; then
  VERSION="$1"
else
  VERSION=$(cat VERSION 2>/dev/null || echo 0.1.0)
fi
NAME="tekno-llm-router"
BUILD="dist/build"
STAGE="dist/stage"
LDFLAGS="-s -w -X main.Version=$VERSION"

echo "==> Tekno LLM Router $VERSION paketleniyor"
python3 scripts/make-icon.py >/dev/null

rm -rf "$BUILD" "$STAGE"
mkdir -p "$BUILD" "$STAGE"

build() { # <os> <arch> <fmt>
  os=$1; arch=$2; fmt=$3
  out="$BUILD/$os-$arch"
  mkdir -p "$out"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" \
    -o "$out/llm-router$fmt" ./cmd/llm-router
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" \
    -o "$out/llm-router-connect$fmt" ./cmd/llm-router-connect
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" \
    -o "$out/claude-bridge$fmt" ./cmd/claude-bridge
}

echo "==> Derleniyor (windows/linux amd64+arm64, darwin amd64+arm64)"
build windows amd64 .exe
build windows arm64 .exe
build linux amd64 ""
build linux arm64 ""
build darwin amd64 ""
build darwin arm64 ""

# ---------------------------------------------------------------- Windows
stage_windows() { # <arch> <ziparch>
  arch=$1; label=$2
  dir="$STAGE/$NAME-$VERSION-windows-$label"
  app="$dir/TeknoLLMRouter"
  mkdir -p "$app/data" "$app/docs"
  cp "$BUILD/windows-$arch/llm-router.exe" "$app/llm-router.exe"
  cp "$BUILD/windows-$arch/llm-router-connect.exe" "$app/llm-router-connect.exe"
  cp "$BUILD/windows-$arch/claude-bridge.exe" "$app/claude-bridge.exe"
  cp packaging/icons/icon.ico "$app/icon.ico"
  cat > "$app/Tekno LLM Router.bat" <<'BAT'
@echo off
title Tekno LLM Router
cd /d "%~dp0"
echo Tekno LLM Router baslatiliyor...
start "" /min llm-router.exe
timeout /t 2 >nul
start "" http://127.0.0.1:8788
BAT
  cat > "$app/Durdur.bat" <<'BAT'
@echo off
title Tekno LLM Router - Durdur
taskkill /IM llm-router.exe /F >nul 2>&1
taskkill /IM claude-bridge.exe /F >nul 2>&1
echo Durduruldu.
timeout /t 2 >nul
BAT
  cat > "$app/OKU-BENI.txt" <<'TXT'
Tekno LLM Router - Windows
==========================

Kurulum gerekmez. "Tekno LLM Router.bat" dosyasina cift tiklayin.
Tarayici 2 saniye icinde acilir: http://127.0.0.1:8788

Ilk calistirmada yonetim parolasi bir kez gosterilir.
Parolayi kaydedin. Kaybederseniz: llm-router.exe --reset-admin

Durdurmak icin "Durdur.bat".
Yapilandirma: %USERPROFILE%\.config\llm-router\config.json
Veri:         %USERPROFILE%\.local\share\llm-router\

Claude aboneligi kopru icin: claude-bridge.exe
  - "claude" CLI kurulu ve giris yapilmis olmali
  - claude-bridge.exe ayri pencerede calistirilir (127.0.0.1:8791)

Windows Defender/SmartScreen imzasiz uygulama uyarisi verebilir.
TXT
  cp README.md CHANGELOG.md "$app/"
  cp docs/PRICES.md docs/SECURITY.md docs/CLAUDE-CODE.md "$app/docs/" 2>/dev/null || true
  cp packaging/FIRST-RUN.txt "$dir/" 2>/dev/null || true
  (cd "$STAGE" && zip -qr "../$NAME-$VERSION-windows-$label.zip" "$(basename "$dir")")
  rm -rf "$dir"
}

# ---------------------------------------------------------------- Linux/macOS
stage_unix() { # <os> <arch> <label> <fmt>
  os=$1; arch=$2; label=$3; fmt=$4
  dir="$STAGE/$NAME-$VERSION-$label"
  mkdir -p "$dir/data" "$dir/docs" "$dir/systemd" "$dir/share/icons/hicolor/256x256/apps"
  cp "$BUILD/$os-$arch/llm-router" "$dir/llm-router"
  cp "$BUILD/$os-$arch/llm-router-connect" "$dir/llm-router-connect"
  cp "$BUILD/$os-$arch/claude-bridge" "$dir/claude-bridge"
  chmod 755 "$dir/llm-router" "$dir/llm-router-connect" "$dir/claude-bridge"
  cp packaging/icons/icon-256.png "$dir/share/icons/hicolor/256x256/apps/tekno-llm-router.png"
  cp packaging/install.sh "$dir/install.sh"
  chmod 755 "$dir/install.sh"

  cat > "$dir/tekno-llm-router.desktop" <<'DESK'
[Desktop Entry]
Type=Application
Name=Tekno LLM Router
Comment=Yerel LLM yönlendirici
Exec=sh -c "llm-router >/dev/null 2>&1 & sleep 1; xdg-open http://127.0.0.1:8788"
Icon=tekno-llm-router
Terminal=false
Categories=Development;Utility;
Keywords=llm;router;api;ai;
DESK

  cat > "$dir/Tekno LLM Router.sh" <<'SH'
#!/bin/sh
# Tekno LLM Router — portatif başlatıcı
DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
export PATH="$DIR:$PATH"
"$DIR/llm-router" &
sleep 1
if command -v xdg-open >/dev/null 2>&1; then xdg-open http://127.0.0.1:8788
elif command -v open >/dev/null 2>&1; then open http://127.0.0.1:8788
else echo "Tarayıcıda açın: http://127.0.0.1:8788"; fi
wait
SH
  chmod 755 "$dir/Tekno LLM Router.sh"

  if [ "$os" = "linux" ]; then
    cp packaging/llm-router.service "$dir/systemd/"
    cp packaging/claude-bridge.service "$dir/systemd/" 2>/dev/null || true
  fi

  cp README.md CHANGELOG.md "$dir/"
  cp docs/PRICES.md docs/SECURITY.md docs/CLAUDE-CODE.md "$dir/docs/" 2>/dev/null || true
  cp packaging/FIRST-RUN.txt "$dir/" 2>/dev/null || true

  if [ "$os" = "darwin" ]; then
    tar -C "$STAGE" -czf "dist/$NAME-$VERSION-$label.tar.gz" "$(basename "$dir")"
  else
    tar -C "$STAGE" -czf "dist/$NAME-$VERSION-$label.tar.gz" "$(basename "$dir")"
  fi
  rm -rf "$dir"
}

echo "==> Paketler hazırlanıyor"
stage_windows amd64 amd64
stage_windows arm64 arm64
stage_unix linux amd64 linux-amd64 ""
stage_unix linux arm64 linux-arm64 ""
stage_unix darwin amd64 darwin-amd64 ""
stage_unix darwin arm64 darwin-arm64 ""

# Kaynak arşivi — KİŞİSEL VERİSİZ.
# Dağıtım/tünel/snapshot betikleri ve altyapı adresleri kaynak arşivine GİRMEZ.
SRCSTAGE="$STAGE/src"
mkdir -p "$SRCSTAGE/$NAME-$VERSION-source"
git ls-files -z | while IFS= read -r -d '' f; do
  case "$f" in
    scripts/deploy-laptop.sh|scripts/laptop-setup-tunnel.sh|scripts/snapshot.sh|scripts/install-git-hook.sh|docs/DEPLOY-LAPTOP.md) continue ;;
    dist/*|data/*) continue ;;
  esac
  dest="$SRCSTAGE/$NAME-$VERSION-source/$f"
  mkdir -p "$(dirname "$dest")"
  cp "$f" "$dest"
done
tar -C "$SRCSTAGE" -czf "dist/$NAME-$VERSION-source.tar.gz" "$NAME-$VERSION-source" || true
rm -rf "$SRCSTAGE"

# Hepsi bir arada
mkdir -p "$STAGE/all"
cp dist/"$NAME-$VERSION"-*.tar.gz dist/"$NAME-$VERSION"-*.zip "$STAGE/all/" 2>/dev/null || true
cp README.md CHANGELOG.md "$STAGE/all/" 2>/dev/null || true
(cd "$STAGE/all" && zip -qr "../../$NAME-$VERSION-all-platforms.zip" .)
rm -rf "$STAGE"

(cd dist && sha256sum "$NAME"-$VERSION-*.tar.gz "$NAME"-$VERSION-*.zip > SHA256SUMS.txt 2>/dev/null || true)

echo
ls -lh dist/*.zip dist/*.tar.gz 2>/dev/null
echo
echo "Sürüm: $VERSION"
echo "Paketler: $ROOT/dist"
