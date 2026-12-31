#!/usr/bin/env bash
# Extract the latest CHANGELOG.md section for goreleaser --release-notes.
# Usage: scripts/release-notes.sh [CHANGELOG.md] > /tmp/notes.md
set -euo pipefail
file="${1:-CHANGELOG.md}"
if [[ ! -f "$file" ]]; then
  echo "missing $file" >&2
  exit 1
fi
# Skip the title line "# Changelog", then take from the first ## until the next ## or EOF.
awk '
  BEGIN { printing = 0 }
  /^## / {
    if (printing) exit
    printing = 1
    print
    next
  }
  printing { print }
' "$file"
