# Configuration

## Snapshot input

```bash
alerthush findings --snapshot snap.json
export ALERTHUSH_SNAPSHOT=snap.json
alerthush top
```

Live (no snapshot): pass `--url` / `ALERTHUSH_URL` and commands will scan on the fly with a default 14d window.

## Analysis YAML

```bash
alerthush findings --config examples/alerthush.yaml -s snap.json
```

```yaml
ignore_alert_names: []          # extra names; Watchdog/InfoInhibitor ignored by default
ignore_groups: []
include_sentinels: false
thresholds:
  flap_min_episodes: 8
  flap_max_median: 10m
  always_firing_share: 0.85
  short_lived_median: 5m
  short_lived_min_episodes: 5
  noisy_episode_share: 0.25
  high_cardinality_min: 50
  cofire_min_overlap: 0.85
  suggest_for_percentile: 0.75
severity_overrides:
  never_fired: info
```

## Output

| `--format` | Use |
|------------|-----|
| `auto` / `table` / `compact` | Styled terminal tables + sparklines |
| `json` / `csv` / `markdown` | Machine formats |

`--no-color` and `NO_COLOR` disable ANSI. `--fail-on high` exits 2 for CI — see [ci-gating.md](ci-gating.md).

## Scan knobs

```bash
alerthush scan --url http://localhost:9090 --window 14d --step 2m --gentle 50ms -o snap.json
alerthush scan --url http://localhost:9090 --skip-metric-check -o snap.json

# VictoriaMetrics / metrics-only stores: rules live on vmalert (or a ruler).
alerthush scan --url http://victoriametrics:8428 --rules-url http://vmalert:8880 --window 7d -o snap.json
```

`--rules-url` fetches `/api/v1/rules` from a different base than `--url` (used for `ALERTS` history). If the snapshot has zero alerting rules, alerthush warns and suggests `--rules-url`.

Range queries are chunked and paced (`--gentle`) to stay within server limits. Prefer `--step` ≤ the rule evaluation interval so short flaps are not under-counted.

Invalid `--format` and `--fail-on` values are rejected with a non-zero exit.
