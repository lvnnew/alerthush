# Findings reference

| Kind | Severity | Meaning |
|------|----------|---------|
| `flapping` | high | Many short firing episodes |
| `always_firing` | critical | Covers most of the analysis window |
| `short_lived` | medium | Median episode below threshold |
| `noisy` | high | Dominates cluster episode volume |
| `high_cardinality` | medium | Too many distinct label sets |
| `co_firing` | low | Near-duplicate timelines (inhibit candidates) |
| `never_fired` | info | No firing in window (rare criticals can be fine) |
| `missing_metric` | high | Rule references a metric with no series |
| `broken_rule` | critical | Rule health `err` / lastError set |
| `missing_for` | low | No `for:` despite observed episodes |
| `missing_severity` | info | No `labels.severity` |
| `missing_runbook` | info | No `runbook_url` annotation |

Sentinel alerts (`Watchdog`, `InfoInhibitor`, …) are ignored by default.

Recommendations for flapping / short-lived / noisy alerts suggest `for:` / `keep_firing_for:` with a **backtested** episode reduction estimate. Numbers are approximate — reconstructed from sampled `ALERTS` range queries.

### Live example

```bash
alerthush demo
alerthush findings -s /tmp/alerthush-demo.json --kind flapping
alerthush explain AcmeAPIHighLatency -s /tmp/alerthush-demo.json
```
