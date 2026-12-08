#!/usr/bin/env bash
# Yerel router'ı kaynaktan yeniden derleyip yeniden başlatır (derleme hatasında eskisi çalışmaya devam eder).
set -euo pipefail
cd "$(dirname "$0")/.."
exec 9>/tmp/llm-router-deploy.lock; flock -n 9 || exit 0   # eşzamanlı çalışmayı engelle
sleep 2                                                    # art arda düzenlemeleri topla
go build -o /tmp/llmr-new ./cmd/llm-router
go build -o /tmp/bridge-new ./cmd/claude-bridge
if ! cmp -s /tmp/bridge-new "$HOME/.local/bin/claude-bridge"; then
  systemctl --user stop llm-router-claude-bridge.service
  cp /tmp/bridge-new "$HOME/.local/bin/claude-bridge"
  systemctl --user start llm-router-claude-bridge.service
fi
cmp -s /tmp/llmr-new "$HOME/.local/bin/llm-router" && exit 0
systemctl --user stop llm-router.service
cp /tmp/llmr-new "$HOME/.local/bin/llm-router"
systemctl --user start llm-router.service
echo "yerel router güncellendi: $(date +%T)"
