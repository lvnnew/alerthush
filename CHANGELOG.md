# Changelog

## 0.1.0 — 2026-12-31

### Features

- Initial public CLI: `scan`, `top`, `findings`, `explain`, `report`, `demo`
- Read-only Prometheus-compatible client with chunked range queries and env-based auth
- Findings: flapping, always-on, short-lived, frequent, noisy, high cardinality, co-firing, never fired, missing metrics, broken rules, missing `for` / severity / runbook, ambiguous names
- Evidence-backed `for` / `keep_firing_for` suggestions with condition-duration backtests (pending+firing); never treat “silence everything” as a win
- Flapping requires short inter-episode gaps (per label set); long-gap chatter is short-lived/frequent at lower severity
- Adaptive range step ≤ evaluation interval (cap ~1m), aligned boundaries, ALERTS_FOR_STATE / changes() cross-check
- PromQL parser for metric existence probes (no label-as-metric false positives); batched/cached series checks
- Local rule patches via YAML node positions → real unified diffs (`git apply`), PrometheusRule + multi-doc, group/expr/labels match
- Timeline co-firing clusters; URL userinfo stripped from logs/snapshots/errors
- In-process deterministic demo (~30 alerts, hundreds of episodes); HTML overview with recommendations, noise reduction, episode timeline, footer disclaimer
- Unit tests + e2e against real Prometheus 3.3.1 with OpenMetrics backfill; CI windows artifact; GoReleaser + Dockerfile
- Engine regression suite (`test/engine`, `make engine-test`) with predicted-vs-engine table

### QA fixes for 0.1.0

- Episode reconstruction: no multi-step glue across gaps; honor per-group evaluation interval (never suggest `for` below the interval)
- Recommendations: require material reduction (≥20% and ≥3 episodes); pick a single best change of `for` or `keep_firing_for`; headline/episodes_after/YAML describe the same change; warn when keep holds for many hours
- `keep_firing_for` backtest strips existing keep/`for` from ALERTS before simulating a candidate; never suggest a weaker keep than the rule already has
- MatRaiseFor: wall-clock condition windows without over-padding + `>= for` backtest (no false total silence)
- VictoriaMetrics: `scan --rules-url` for vmalert; clear warning when zero alerting rules are found
- Rules API: accept Prom/Thanos `keepFiringFor` and vmalert `keep_firing_for` (seconds or duration strings); same for `duration`/`for` and group `interval`; warn when those fields are absent instead of silently treating them as 0
- Thanos HA: dedupe identical rules across replicas so recommendations are not dropped as ambiguous
- `always_firing` evaluated per series (staggered multi-series flaps are not perpetual)
- `co_firing` clustered into related groups (cap 50) instead of 200 pair findings
- `--patch` matches duplicate alert names by group/expr/labels; clear group-mismatch errors; flow-style YAML; `explain` without `--group` does not mix findings across groups
- Reject invalid `--format` / `--fail-on`; `missing_metric` links alert names (severity low); report UX: no stray arrow / conflicting “Set for” next to keep-only recs
