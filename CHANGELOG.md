# Changelog

## 0.1.0 — unreleased

- Initial public CLI: `scan`, `top`, `findings`, `explain`, `report`, `demo`
- Read-only Prometheus-compatible client with chunked range queries and env-based auth
- Findings: flapping, always-on, short-lived, noisy, high cardinality, co-firing, never fired, missing metrics, broken rules, missing `for` / severity / runbook
- Evidence-backed `for` / `keep_firing_for` suggestions with sampled backtests
- Optional local rule-file patch suggestions (`explain --patch`)
- Self-contained HTML report (dashboard, heatmap, filters, light/dark)
- Embedded demo dataset (invented service names only)
- Unit tests + e2e against real Prometheus; CI windows artifact; GoReleaser + Dockerfile
