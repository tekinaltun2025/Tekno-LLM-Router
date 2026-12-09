#!/usr/bin/env bash
# Yerel router'ı kaynaktan yeniden derleyip yeniden başlatır (derleme hatasında eskisi çalışmaya devam eder).
set -euo pipefail
cd "$(dirname "$0")/.."
RUNDIR="${XDG_RUNTIME_DIR:-}"
[ -n "$RUNDIR" ] && [ -d "$RUNDIR" ] || RUNDIR="${TMPDIR:-/tmp}"
exec 9>"$RUNDIR/llm-router-deploy.lock"; flock -n 9 || exit 0   # eşzamanlı çalışmayı engelle
TMP="$(mktemp -d "$RUNDIR/llmr-deploy.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT
sleep 2                                                    # art arda düzenlemeleri topla
# Derleme hatasında set -e burada durur; eski ikililer ve servisler dokunulmaz kalır.
go build -o "$TMP/llmr-new" ./cmd/llm-router
go build -o "$TMP/bridge-new" ./cmd/claude-bridge
mkdir -p "$HOME/.local/bin"
if ! cmp -s "$TMP/bridge-new" "$HOME/.local/bin/claude-bridge"; then
  systemctl --user stop llm-router-claude-bridge.service || true   # birim yoksa betik düşmesin
  cp "$TMP/bridge-new" "$HOME/.local/bin/claude-bridge"
  systemctl --user start llm-router-claude-bridge.service || true
fi
cmp -s "$TMP/llmr-new" "$HOME/.local/bin/llm-router" && exit 0
systemctl --user stop llm-router.service || true
cp "$TMP/llmr-new" "$HOME/.local/bin/llm-router"
systemctl --user start llm-router.service || true
echo "yerel router güncellendi: $(date +%T)"
