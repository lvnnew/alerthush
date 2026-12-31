#!/usr/bin/env bash
# Extract the latest CHANGELOG.md section for goreleaser --release-notes.
# Usage: scripts/release-notes.sh [CHANGELOG.md] > /tmp/notes.md
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
FILE="${1:-$ROOT/CHANGELOG.md}"
if [[ ! -f "$FILE" ]]; then
  echo "missing $FILE" >&2
  exit 1
fi
awk '
  BEGIN { printing = 0 }
  /^## / {
    if (printing) exit
    printing = 1
    print
    next
  }
  printing { print }
' "$FILE"
