#!/bin/sh
# Tekno LLM Router — parola sıfırlama başlatıcısı: .command dosyasını Terminal'de açar.
DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec /usr/bin/open -a Terminal "$DIR/../Resources/tekno-llm-router-reset-password.command"
