# Changelog

## 0.1.0 — unreleased

- Initial public CLI: `scan`, `top`, `findings`, `explain`, `report`, `demo`
- Read-only Prometheus-compatible client with chunked range queries and env-based auth
- Findings: flapping, always-on, short-lived, frequent, noisy, high cardinality, co-firing, never fired, missing metrics, broken rules, missing `for` / severity / runbook, ambiguous names
- Evidence-backed `for` / `keep_firing_for` suggestions with condition-duration backtests (pending+firing); never treat “silence everything” as a win
- Flapping requires short inter-episode gaps (per label set); long-gap chatter is short-lived/frequent at lower severity
- Adaptive range step ≤ evaluation interval (cap ~1m), aligned boundaries, ALERTS_FOR_STATE / changes() cross-check
- PromQL parser for metric existence probes (no label-as-metric false positives); batched/cached series checks
- Local rule patches via YAML node positions → real unified diffs (`git apply`), PrometheusRule + multi-doc, group match
- Timeline co-firing (not hour-of-day histograms); URL userinfo stripped from logs/snapshots/errors
- In-process deterministic demo (~30 alerts, hundreds of episodes); HTML overview with recommendations, noise reduction, episode timeline, footer disclaimer
- Unit tests + e2e against real Prometheus 3.3.1 with OpenMetrics backfill; CI windows artifact; GoReleaser + Dockerfile
