package analyze

import (
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func TestFineStepCountsNinetySecondGaps(t *testing.T) {
	// 6 episodes with 90s gaps — with step=1m should reconstruct ~6, not merge to 4.
	end := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var samples []prom.Sample
	// Pattern: on 1m, off 90s, repeated 6 times — sample every 15s so gaps are visible,
	// then rebuild with 1m step via downsampling? Better: emit at 15s resolution then
	// QueryRange-like at 1m would still see on samples.
	// Episode i: fire for 60s starting at t=i*(60+90)s.
	for i := 0; i < 6; i++ {
		s := start.Add(time.Duration(i) * 150 * time.Second)
		for t0 := s; t0.Before(s.Add(60 * time.Second)); t0 = t0.Add(15 * time.Second) {
			samples = append(samples, prom.Sample{T: t0, V: 1})
		}
	}
	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{Start: start, End: end, Step: 15 * time.Second, AvailableStart: start},
		Rules:  []prom.RuleGroup{{Name: "g", Interval: 15, Rules: []prom.Rule{{Name: "Gap90", Type: "alerting"}}}},
		Series: []prom.Series{{Metric: map[string]string{"alertname": "Gap90", "alertstate": "firing"}, Values: samples}},
	}
	stats := BuildStats(snap)
	if len(stats) != 1 {
		t.Fatalf("stats=%d", len(stats))
	}
	if n := len(stats[0].Episodes); n != 6 {
		t.Fatalf("expected 6 episodes with fine step, got %d", n)
	}
}

func TestSuggestStepCapsAtEvalAndOneMinute(t *testing.T) {
	if got := prom.SuggestStep(5*24*time.Hour, 15*time.Second); got != 15*time.Second {
		t.Fatalf("5d/15s eval → %s", got)
	}
	if got := prom.SuggestStep(5*24*time.Hour, time.Minute); got != time.Minute {
		t.Fatalf("5d/1m eval → %s", got)
	}
	// Unknown eval: still ≤1m for multi-day windows.
	if got := prom.SuggestStep(5*24*time.Hour, 0); got > time.Minute {
		t.Fatalf("5d/unknown eval must not exceed 1m, got %s", got)
	}
}
