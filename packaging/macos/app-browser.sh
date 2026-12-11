#!/bin/sh
# Tekno LLM Router — tarayıcı başlatıcı.
# Yönetim ekranı yanıt vermiyorsa sunucuyu arka planda başlatır, sonra tarayıcıyı açar.
BIN=/usr/local/lib/tekno-llm-router/llm-router
URL=http://127.0.0.1:8788

# curl, bağlantı kurulursa (HTTP kodu ne olursa olsun) 0 döner; kurulamazsa 7.
up() { /usr/bin/curl -s -o /dev/null --max-time 2 "$URL/"; }

if ! up; then
  /usr/bin/nohup "$BIN" >/dev/null 2>&1 </dev/null &
  i=0
  while [ "$i" -lt 15 ]; do
    sleep 1
    up && break
    i=$((i + 1))
  done
fi
exec /usr/bin/open "$URL"
