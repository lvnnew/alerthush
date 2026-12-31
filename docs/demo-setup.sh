#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p /tmp/demo-rules
cat > /tmp/demo-rules/globex.yml <<'EOF'
groups:
  - name: globex.kube
    interval: 30s
    rules:
      - alert: GlobexPodRestarts
        expr: increase(kube_pod_container_status_restarts_total{namespace="globex"}[15m]) > 0
        labels:
          team: globex
        annotations:
          summary: "Pod restarts in globex"
EOF
# Prefer a freshly built binary on PATH for the recording.
if [[ ! -x /tmp/alerthush ]]; then
  (cd "$ROOT" && go build -o /tmp/alerthush ./cmd/alerthush)
fi
export PATH="/tmp:${PATH}"
export PS1='$ '
export COLUMNS="${COLUMNS:-80}"
export ALERTHUSH_ASCII=1
