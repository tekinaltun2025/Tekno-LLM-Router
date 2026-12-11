#!/bin/sh
# Tekno LLM Router — terminal başlatıcı: .command dosyasını Terminal'de açar.
DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec /usr/bin/open -a Terminal "$DIR/../Resources/tekno-llm-router-terminal.command"
