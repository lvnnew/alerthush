package analyze

import (
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/config"
	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func TestFrequentNotFlappingWhenGapsLong(t *testing.T) {
	// 36 ten-minute episodes every 2 hours — short duration but long gaps → not flapping.
	end := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)
	start := end.Add(-3 * 24 * time.Hour)
	step := time.Minute
	var samples []prom.Sample
	for i := 0; i < 36; i++ {
		s := start.Add(time.Duration(i) * 2 * time.Hour)
		for t0 := s; t0.Before(s.Add(10 * time.Minute)); t0 = t0.Add(step) {
			samples = append(samples, prom.Sample{T: t0, V: 1})
		}
	}
	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{Start: start, End: end, Step: step, AvailableStart: start},
		Rules: []prom.RuleGroup{{Name: "g", Rules: []prom.Rule{
			{Name: "Periodic", Type: "alerting", Duration: 60},
		}}},
		Series: []prom.Series{{
			Metric: map[string]string{"alertname": "Periodic", "alertstate": "firing"},
			Values: samples,
		}},
	}
	cfg, _ := config.Load("")
	res := Analyze(snap, cfg)
	var flap, frequent, shortLived, noisy int
	for _, f := range res.Findings {
		if f.AlertName != "Periodic" {
			continue
		}
		switch f.Kind {
		case KindFlapping:
			flap++
		case KindFrequent:
			frequent++
		case KindShortLived:
			shortLived++
		case KindNoisy:
			noisy++
		}
	}
	if flap > 0 {
		t.Fatalf("should not be flapping with 2h gaps; findings=%v", res.Findings)
	}
	// Deduped: at most one of short_lived/frequent/noisy
	volume := frequent + shortLived + noisy
	if volume != 1 {
		t.Fatalf("expected exactly one volume finding after dedupe, got frequent=%d short=%d noisy=%d", frequent, shortLived, noisy)
	}
}

func TestFlappingRequiresShortGaps(t *testing.T) {
	end := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	start := end.Add(-24 * time.Hour)
	step := time.Minute
	var samples []prom.Sample
	// 20 episodes of 5m with 10m gaps — flapping.
	t0 := start
	for i := 0; i < 20; i++ {
		for s := t0; s.Before(t0.Add(5 * time.Minute)); s = s.Add(step) {
			samples = append(samples, prom.Sample{T: s, V: 1})
		}
		t0 = t0.Add(15 * time.Minute)
	}
	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{Start: start, End: end, Step: step, AvailableStart: start},
		Rules:  []prom.RuleGroup{{Name: "g", Rules: []prom.Rule{{Name: "Flap", Type: "alerting"}}}},
		Series: []prom.Series{{Metric: map[string]string{"alertname": "Flap", "alertstate": "firing"}, Values: samples}},
	}
	res := Analyze(snap, nil)
	found := false
	for _, f := range res.Findings {
		if f.Kind == KindFlapping && f.AlertName == "Flap" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected flapping, got %#v", res.Findings)
	}
}
