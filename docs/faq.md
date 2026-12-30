# FAQ

**Does alerthush modify Prometheus?**  
No. Read-only HTTP APIs only. `--patch` emits a unified diff for *local* rule files you apply yourself.

**Why is available history shorter than `--window`?**  
Retention, remote-read gaps, or a fresh TSDB. alerthush detects this and prints a note; findings cover only available data.

**Are backtests exact?**  
No. Episodes are reconstructed from sampled `ALERTS` series. Short blips between steps may be missed or merged. Suggested `for` values are honest approximations.

**VictoriaMetrics / Mimir / Thanos?**  
Supported where they expose Prometheus HTTP APIs. Use the correct base path (e.g. Mimir `/prometheus`).
