#!/bin/sh
# VERSION dosyasındaki sürümün yama (patch) numarasını bir artırır.
# 0.2.0 -> 0.2.1, 0.2.9 -> 0.2.10
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
FILE="$ROOT/VERSION"
CUR=$(cat "$FILE" 2>/dev/null || echo 0.1.0)
MAJOR=$(echo "$CUR" | cut -d. -f1)
MINOR=$(echo "$CUR" | cut -d. -f2)
PATCH=$(echo "$CUR" | cut -d. -f3)
[ -n "$PATCH" ] || PATCH=0
NEW="$MAJOR.$MINOR.$((PATCH + 1))"
printf '%s\n' "$NEW" > "$FILE"
printf '%s\n' "$NEW"
