# Engine regression suite

Prometheus **rules engine** ground truth for `for` / `keep_firing_for` noise fixes. This directory is a **separate Go module** so root `go test ./...` does not pull Prometheus TSDB/rule-eval dependencies.

## What it covers

| Case | Pattern |
|------|---------|
| `MatRaiseFor` | Existing `for: 1m`, irregular shorts — raising `for` must give **partial** reduction, not silence |
| `MatFlapKeep`, `MatBlips`, `MatForAndKeep` | Flapping / short recovery gaps — `keep_firing_for` wins |
| `MatMultiSeries` | Eight staggered series |
| `MatSlowEval` | `interval: 5m` — episode durations are multiples of 5m (79 episodes / 119 firing samples per 7d window, not 1m-step over-count) |
| `CtrlAlways` | Always-on control (no material reco) |
| `FreshHasKeep` | Existing `keep_firing_for: 5m` (4m/8m) — never suggest weaker keep |
| `FreshKeepIrreg` | Existing keep + irregular gaps — candidate must exceed existing |
| `FreshHasBoth` | Existing `for`+`keep` — strip both before backtest |

Tests build metrics → evaluate alerting rules → write `ALERTS` into TSDB (with StaleNaN like Prometheus). `suggest_test.go` builds an alerthush snapshot from those series, runs `analyze.SuggestFor`, re-evaluates with the suggested patch, and compares predicted vs engine episode counts.

## Run

From the repo root:

```bash
make engine-test
```

Or directly:

```bash
cd test/engine && go test -count=1 -timeout 20m ./...
```

Optional table dump:

```bash
ENGINE_PRINT_SUGGEST=1 cd test/engine && go test -run TestSuggestForPrintsOnVerbose -v
```

## Layout

- `harness/cases.go` — lean scenario definitions
- `harness/eval.go` — TSDB backfill, `rules.AlertingRule.Eval`, episode counting
- `engine_test.go` — ground truth + material patch assertions
- `suggest_test.go` — `SuggestFor` vs engine re-eval

`replace github.com/lvnnew/alerthush => ../..` links the parent module for `internal/analyze` only.