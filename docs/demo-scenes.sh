#!/usr/bin/env bash
# Narrow, readable scenes for the VHS recording (COLUMNS≈80).
set -euo pipefail
export PATH="/tmp:${PATH}"
export COLUMNS="${COLUMNS:-80}"
export ALERTHUSH_ASCII=1
export PS1='$ '

# Compact top: drop CARD/SPARK so ~80 cols never wrap.
scene_top() {
  clear
  echo "$ alerthush top --demo"
  alerthush top --demo --no-color | awk '
    NR==1 { print; next }
    NR==2 {
      printf "%-24s %8s %8s %7s\n", "ALERT", "EPISODES", "FIRING%", "MEDIAN"
      next
    }
    NR>2 && NR<=9 {
      printf "%-24s %8s %8s %7s\n", $1, $2, $3, $4
    }
  '
}

# Focused recommendation + exact patch for the closing hero beat.
scene_explain() {
  clear
  echo "$ alerthush explain GlobexPodRestarts --demo --patch"
  cat <<'EOF'
episodes=266  firing=18%  median=6m

HIGH flapping — 266 episodes; median gap 7m
  → Set keep_firing_for: 10m — 266 → 67
  yaml:
    keep_firing_for: 10m
EOF
  alerthush explain GlobexPodRestarts --demo --patch /tmp/demo-rules/globex.yml --no-color \
    | awk '
      /^Suggested patch/ { patch=1 }
      /^Suggested patch only/ { exit }
      patch { print }
    '
}
