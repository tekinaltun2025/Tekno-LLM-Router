#!/bin/sh
# Tekno LLM Router — Linux ve macOS kurulumu.
# Kök yetkisi gerekmez; servis kurulumu isteğe bağlıdır (--service).
set -eu

OS=$(uname -s)
ARCH=$(uname -m)
case "$OS" in
  Linux) ;;
  Darwin) ;;
  *) echo "Bu kurulum Linux/macOS içindir. Windows'ta 'Tekno LLM Router.exe' (CLI paketinde '.bat') kullanın." >&2; exit 1 ;;
esac
case "$ARCH" in
  x86_64|amd64) ;;
  arm64|aarch64) ;;
  *) echo "Desteklenmeyen mimari: $ARCH" >&2; exit 1 ;;
esac

DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# Paket sürümü: desktop | cli | desktop-cli (dosya yoksa tam sürüm sayılır).
EDITION=$(cat "$DIR/EDITION" 2>/dev/null || echo desktop-cli)
BIN_DIR=${TEKNO_BIN_DIR:-"$HOME/.local/bin"}
WANT_SERVICE=0
for arg in "$@"; do
  [ "$arg" = "--service" ] && WANT_SERVICE=1
done

mkdir -p "$BIN_DIR"
chmod +x "$DIR/llm-router" "$DIR/llm-router-connect" "$DIR/claude-bridge" 2>/dev/null || true
cp "$DIR/llm-router" "$BIN_DIR/llm-router"
cp "$DIR/llm-router-connect" "$BIN_DIR/llm-router-connect"
cp "$DIR/claude-bridge" "$BIN_DIR/claude-bridge" 2>/dev/null || true
chmod 755 "$BIN_DIR/llm-router" "$BIN_DIR/llm-router-connect" "$BIN_DIR/claude-bridge" 2>/dev/null || true

# Masaüstü kısayolu ve simge (Linux)
if [ "$OS" = "Linux" ]; then
  ICON_DIR="$HOME/.local/share/icons/hicolor/256x256/apps"
  APP_DIR="$HOME/.local/share/applications"
  mkdir -p "$ICON_DIR" "$APP_DIR"
  if [ -f "$DIR/share/icons/hicolor/256x256/apps/tekno-llm-router.png" ]; then
    cp "$DIR/share/icons/hicolor/256x256/apps/tekno-llm-router.png" "$ICON_DIR/tekno-llm-router.png"
  fi
  if [ -f "$DIR/tekno-llm-router.desktop" ]; then
    # İlk çağrı Exec=sh -c "llm-router ...; satırın geri kalanındaki ("cli" sürümünde
    # birkaç) " llm-router " çağrıları da kurulu yola çevrilir (masaüstü oturumunun
    # PATH'inde ~/.local/bin olmayabilir).
    sed -e "s|Exec=sh -c \"llm-router|Exec=sh -c \"$BIN_DIR/llm-router|" \
        -e "/^Exec=/s| llm-router | $BIN_DIR/llm-router |g" \
      "$DIR/tekno-llm-router.desktop" > "$APP_DIR/tekno-llm-router.desktop"
    chmod 644 "$APP_DIR/tekno-llm-router.desktop"
  fi
  command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$APP_DIR" >/dev/null 2>&1 || true
fi

if [ "$WANT_SERVICE" = "1" ] && [ "$OS" = "Linux" ]; then
  UNIT_DIR="$HOME/.config/systemd/user"
  mkdir -p "$UNIT_DIR"
  if [ -f "$DIR/systemd/llm-router.service" ]; then
    sed "s|ExecStart=.*|ExecStart=$BIN_DIR/llm-router|" \
      "$DIR/systemd/llm-router.service" > "$UNIT_DIR/llm-router.service"
  fi
  if [ -f "$DIR/systemd/claude-bridge.service" ]; then
    sed -e "s|ExecStart=.*|ExecStart=$BIN_DIR/claude-bridge -addr 127.0.0.1:8791|" \
      "$DIR/systemd/claude-bridge.service" > "$UNIT_DIR/llm-router-claude-bridge.service"
  fi
  systemctl --user daemon-reload
  systemctl --user enable --now llm-router.service
  echo "systemd kullanıcı servisi kuruldu ve başlatıldı."
fi

echo
echo "Kuruldu: $BIN_DIR"
echo
case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *) echo "PATH'e ekleyin:"
     echo "  export PATH=\"$BIN_DIR:\$PATH\""
     echo ;;
esac
case "$EDITION" in
  cli)
    echo "Başlat:      llm-router            (sunucu)  sonra:  llm-router tui   (ya da: Tekno LLM Router.sh)"
    echo "Yönetim:     llm-router tui        (tarayıcı arayüzü yok; bu makinede parola gerekmez)"
    ;;
  desktop)
    echo "Başlat:      llm-router            (ya da: Tekno LLM Router.sh)"
    echo "Yönetim:     http://127.0.0.1:8788 (ilk açılışta parolayı siz belirlersiniz)"
    ;;
  *)
    echo "Başlat:      llm-router            (ya da: Tekno LLM Router.sh)"
    echo "Yönetim:     http://127.0.0.1:8788 (ilk açılışta parolayı siz belirlersiniz)"
    echo "Terminalde:  llm-router tui        (bu makinede parola gerekmez; ya da: Tekno LLM Router Terminal.sh)"
    ;;
esac
echo "API:         http://127.0.0.1:8787/v1"
echo "Parola sıfırla: llm-router --reset-admin   (yeni parolayı sorar)"
if [ "$OS" = "Darwin" ]; then
  echo
  echo "macOS notu: ikili dosyalar kod imzalı değildir. Gatekeeper engellerse:"
  echo "  xattr -d com.apple.quarantine \"$BIN_DIR/llm-router\""
  echo "  xattr -d com.apple.quarantine \"$BIN_DIR/llm-router-connect\""
  echo "  xattr -d com.apple.quarantine \"$BIN_DIR/claude-bridge\""
fi
