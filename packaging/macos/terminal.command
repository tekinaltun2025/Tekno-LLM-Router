#!/bin/sh
# Tekno LLM Router — terminal arayüzü.
# Sunucu çalışmıyorsa başlatır (`status` çıkış kodu 3 = sunucuya ulaşılamadı), sonra
# aynı pencerede tam ekran arayüzü açar. Mantık, arşivdeki "Tekno LLM Router
# Terminal.sh" ile aynıdır; yalnızca ikili yolu kuruludur.
BIN=/usr/local/lib/tekno-llm-router/llm-router
SERVER_PID=

TR=0
case "${LC_ALL:-${LANG:-}}" in tr*) TR=1 ;; esac
say() { if [ "$TR" = 1 ]; then printf '%s\n' "$1"; else printf '%s\n' "$2"; fi; }

"$BIN" status >/dev/null 2>&1
if [ $? -eq 3 ]; then
  say "Tekno LLM Router başlatılıyor..." "Starting Tekno LLM Router..."
  # Sunucu çıktısı arayüzü bozmasın diye atılır (bu makinede parola gerekmez).
  "$BIN" >/dev/null 2>&1 &
  SERVER_PID=$!
  trap 'kill "$SERVER_PID" 2>/dev/null' INT TERM HUP
  i=0
  while [ "$i" -lt 10 ]; do
    sleep 1
    "$BIN" status >/dev/null 2>&1
    [ $? -ne 3 ] && break
    i=$((i + 1))
  done
fi
"$BIN" tui
echo
if [ -n "$SERVER_PID" ]; then
  say "Metin arayüzü kapandı. Yönlendirici arka planda çalışmaya devam ediyor." \
      "The terminal UI has closed. The router keeps running in the background."
  say "  Arayüzü yeniden açmak için : bu uygulamayı yeniden açın (ya da: llm-router tui)" \
      "  To reopen the UI : open this app again (or: llm-router tui)"
  say "  Durdurmak için             : bu pencerede Ctrl+C (ya da: pkill -x llm-router)" \
      "  To stop the router : press Ctrl+C in this window (or: pkill -x llm-router)"
  say "  Bu pencereyi kapatırsanız yönlendirici de durur." \
      "  Closing this window also stops the router."
  wait "$SERVER_PID"
else
  say "Metin arayüzü kapandı. Yönlendirici zaten çalışıyordu; ona dokunulmadı." \
      "The terminal UI has closed. The router was already running; it was left alone."
  say "  Arayüzü yeniden açmak için : bu uygulamayı yeniden açın (ya da: llm-router tui)" \
      "  To reopen the UI : open this app again (or: llm-router tui)"
fi
