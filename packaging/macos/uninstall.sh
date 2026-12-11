#!/bin/sh
# Tekno LLM Router — kaldırma betiği (macOS).  Kullanım: sudo /usr/local/lib/tekno-llm-router/uninstall.sh
# Programı, bağlarını, uygulamaları ve paket makbuzlarını siler.
# Kullanıcı verisi KALIR: ~/.config/llm-router ve ~/.local/share/llm-router.
LIB=/usr/local/lib/tekno-llm-router
PREFIX=io.github.tekinaltun2025.tekno-llm-router

TR=0
case "${LC_ALL:-${LANG:-}}" in tr*) TR=1 ;; esac
say() { if [ "$TR" = 1 ]; then printf '%s\n' "$1"; else printf '%s\n' "$2"; fi; }

if [ "$(id -u)" -ne 0 ]; then
  say "Yönetici yetkisi gerekir: sudo $0" "Administrator rights are required: sudo $0" >&2
  exit 1
fi

for n in llm-router llm-router-connect claude-bridge; do
  l="/usr/local/bin/$n"
  if [ -L "$l" ]; then
    case "$(/usr/bin/readlink "$l")" in
      *tekno-llm-router/*) rm -f "$l" ;;
    esac
  fi
done
rm -rf "/Applications/Tekno LLM Router.app" "/Applications/Tekno LLM Router Terminal.app" \
  "/Applications/Tekno LLM Router Reset Password.app"
for id in base desktop-cli desktop cli; do
  /usr/sbin/pkgutil --forget "$PREFIX.$id" >/dev/null 2>&1 || true
done
rm -rf "$LIB"

say "Tekno LLM Router kaldırıldı." "Tekno LLM Router has been removed."
say "Çalışan bir yönlendirici varsa durdurun: pkill -x llm-router" \
    "If a router is still running, stop it: pkill -x llm-router"
say "Ayarlarınız ve verileriniz silinmedi: ~/.config/llm-router ve ~/.local/share/llm-router" \
    "Your settings and data were NOT deleted: ~/.config/llm-router and ~/.local/share/llm-router"
