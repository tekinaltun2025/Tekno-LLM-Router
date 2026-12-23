#!/bin/sh
# Tekno LLM Router — yönetim parolasını sıfırla (masaüstü girdisi bunu terminalde çalıştırır).
# Yönlendirici çalışırken de olur (aynı SQLite veritabanı); açık yönetim oturumlarını kapatır.
# Yeni parola bu pencerede sorulur (gizli girilir); diske düz metin yazılmaz.
case "${LC_ALL:-${LANG:-}}" in tr*) TR=1 ;; *) TR=0 ;; esac
say() { if [ "$TR" = 1 ]; then printf '%s\n' "$1"; else printf '%s\n' "$2"; fi; }

say "Yönetim parolası sıfırlanıyor; yeni parolayı aşağıda girin (en az 6 karakter; açık oturumlar kapanır)." \
    "Resetting the admin password; enter the new password below (at least 6 characters; open sessions are closed)."
echo
/usr/bin/llm-router --reset-admin
echo
if [ "$TR" = 1 ]; then printf 'Kapatmak için Enter tuşuna basın... '; else printf 'Press Enter to close... '; fi
read -r _
