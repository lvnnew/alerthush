# FAQ

**What does FIRING% mean in `top`?**  
Share of the analysis window the alert spent firing. It is not a share of episode count, so a few long episodes can rank above hundreds of short flaps on this column.

**Does alerthush modify Prometheus?**  
No. Read-only HTTP APIs only. `--patch` emits a unified diff for *local* rule files you apply yourself.

**Why is available history shorter than `--window`?**  
Retention, remote-read gaps, or a fresh TSDB. alerthush detects this and prints a note; findings cover only available data.

**Are backtests exact?**  
No. Episodes are reconstructed from sampled `ALERTS` series. Short blips between steps may be missed or merged. Suggested `for` values are honest approximations.

**VictoriaMetrics / Mimir / Thanos?**  
Supported where they expose Prometheus HTTP APIs. Use the correct base path (e.g. Mimir `/prometheus`).

For **VictoriaMetrics**, ALERTS history is on the metrics URL, but rules live in **vmalert** — pass `--rules-url http://vmalert:8880` (or your ruler). Without it the snapshot silently has 0 rules.

**Thanos HA pairs** may return the same rule twice from replicas. alerthush deduplicates identical name+expr+labels (ignoring `replica` labels) so findings are not all marked ambiguous.

**Why was my `for` suggestion a no-op?**  
Recommendations require a material reduction (≥20% and at least a few episodes). Headline, `episodes_after`, and the YAML snippet describe one change — either `for` or `keep_firing_for`, whichever removes more noise.
