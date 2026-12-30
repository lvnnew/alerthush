//go:build e2e

package e2e_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

// TestKeepFiringForIsPerSeries checks Prometheus keep_firing_for semantics with
// promtool test rules, then asserts alerthush does not merge across label sets.
func TestKeepFiringForIsPerSeries(t *testing.T) {
	dir := t.TempDir()
	promBin := ensurePrometheus(t, dir)
	promtool := filepath.Join(filepath.Dir(promBin), "promtool")
	if _, err := os.Stat(promtool); err != nil {
		t.Skip("promtool not found next to prometheus binary")
	}

	rules := `groups:
  - name: kf
    rules:
      - alert: JobDown
        expr: up == 0
        keep_firing_for: 3m
`
	// job=a fires then recovers; keep_firing_for holds only that series.
	// job=b is healthy during a's hold window — must not inherit a's firing state.
	test := `rule_files:
  - rules.yml
evaluation_interval: 1m
tests:
  - interval: 1m
    input_series:
      - series: 'up{job="a"}'
        values: '0 0 1 1 1 1'
      - series: 'up{job="b"}'
        values: '1 1 1 1 1 1'
    alert_rule_test:
      - eval_time: 3m
        alertname: JobDown
        exp_alerts:
          - exp_labels:
              job: a
`
	if err := os.WriteFile(filepath.Join(dir, "rules.yml"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test.yml"), []byte(test), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(promtool, "test", "rules", "test.yml")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("promtool test rules: %v\n%s", err, out)
	}

	// Analysis fixture matching the review: 3 series, 5m on / ~5h off.
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(48 * time.Hour)
	step := time.Minute
	var series []prom.Series
	for p := 0; p < 3; p++ {
		var vals []prom.Sample
		t0 := start.Add(time.Duration(p) * 20 * time.Minute)
		for t0.Before(end) {
			for s := t0; s.Before(t0.Add(5 * time.Minute)); s = s.Add(step) {
				vals = append(vals, prom.Sample{T: s, V: 1})
			}
			t0 = t0.Add(5 * time.Hour)
		}
		series = append(series, prom.Series{
			Metric: map[string]string{"alertname": "GlobexPodRestarts", "alertstate": "firing", "pod": string(rune('a' + p))},
			Values: vals,
		})
	}
	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{Start: start, End: end, Step: step, AvailableStart: start},
		Rules: []prom.RuleGroup{{Name: "globex", Rules: []prom.Rule{{
			Name: "GlobexPodRestarts", Type: "alerting",
		}}}},
		Series: series,
	}
	stats := analyze.BuildStats(snap)
	if len(stats) != 1 {
		t.Fatalf("stats=%d", len(stats))
	}
	st := stats[0]
	if st.MedianGap < 4*time.Hour {
		t.Fatalf("median gap %s looks mixed across pods", st.MedianGap)
	}
	rec := analyze.SuggestFor(st, nil)
	if rec != nil && rec.SuggestedKeep > 0 {
		t.Fatalf("keep_firing_for must not be suggested from cross-pod gaps: %#v", rec)
	}
}
