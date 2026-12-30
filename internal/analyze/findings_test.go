package analyze

import (
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/config"
	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func TestAnalyzeIgnoresWatchdog(t *testing.T) {
	end := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	start := end.Add(-6 * time.Hour)
	step := time.Minute
	var solid []prom.Sample
	for t0 := start; t0.Before(end); t0 = t0.Add(step) {
		solid = append(solid, prom.Sample{T: t0, V: 1})
	}
	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{Start: start, End: end, Step: step, AvailableStart: start},
		Rules: []prom.RuleGroup{{
			Name: "s",
			Rules: []prom.Rule{
				{Name: "Watchdog", Type: "alerting", Query: "vector(1)"},
				{Name: "RealStuck", Type: "alerting", Query: "up == 0", Duration: 60},
			},
		}},
		Series: []prom.Series{
			{Metric: map[string]string{"alertname": "Watchdog", "alertstate": "firing"}, Values: solid},
			{Metric: map[string]string{"alertname": "RealStuck", "alertstate": "firing"}, Values: solid},
		},
	}
	cfg, _ := config.Load("")
	res := Analyze(snap, cfg)
	for _, f := range res.Findings {
		if f.AlertName == "Watchdog" {
			t.Fatalf("Watchdog should be ignored, got %#v", f)
		}
	}
	found := false
	for _, f := range res.Findings {
		if f.AlertName == "RealStuck" && f.Kind == KindAlwaysFiring {
			found = true
		}
	}
	if !found {
		t.Fatal("expected always_firing for RealStuck")
	}
}

func TestFailOn(t *testing.T) {
	fs := []Finding{{Severity: SeverityLow}, {Severity: SeverityHigh}}
	if !FailOn(fs, SeverityHigh) {
		t.Fatal("expected fail")
	}
	if FailOn(fs, SeverityCritical) {
		t.Fatal("should not fail on critical")
	}
}

func TestHistoryShortNotePreserved(t *testing.T) {
	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{
			Start: time.Now().Add(-14 * 24 * time.Hour), End: time.Now(), Step: time.Minute,
			HistoryShort: true, HistoryNote: "short history",
		},
		Notes: []string{"short history"},
	}
	res := Analyze(snap, nil)
	if res.Window.HistoryShort != true {
		t.Fatal("expected history short")
	}
}
