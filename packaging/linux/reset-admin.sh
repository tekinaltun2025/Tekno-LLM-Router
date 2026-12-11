#!/bin/sh
# Tekno LLM Router — yönetim parolasını sıfırla (masaüstü girdisi bunu terminalde çalıştırır).
# Yönlendirici çalışırken de olur (aynı SQLite veritabanı); açık yönetim oturumlarını kapatır.
# Parola diske yazılmaz: yalnız bu pencerede bir kez gösterilir.
case "${LC_ALL:-${LANG:-}}" in tr*) TR=1 ;; *) TR=0 ;; esac
say() { if [ "$TR" = 1 ]; then printf '%s\n' "$1"; else printf '%s\n' "$2"; fi; }

say "Yönetim parolası sıfırlanıyor; yeni parola aşağıda BİR KEZ gösterilir, hemen kaydedin (açık oturumlar kapanır)." \
    "Resetting the admin password; the new password is shown ONCE below, save it now (open sessions are closed)."
echo
/usr/bin/llm-router --reset-admin
echo
if [ "$TR" = 1 ]; then printf 'Kapatmak için Enter tuşuna basın... '; else printf 'Press Enter to close... '; fi
read -r _
