package snapshot

import (
	"testing"
	"time"
)

func TestGenerateDemoScale(t *testing.T) {
	snap := GenerateDemo(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	names := map[string]struct{}{}
	for _, g := range snap.Rules {
		for _, r := range g.Rules {
			if r.Type == "recording" {
				continue
			}
			names[r.Name] = struct{}{}
		}
	}
	if n := len(names); n < 30 || n > 45 {
		t.Fatalf("alert rule count %d want 30–45", n)
	}
	// Episode count should be hundreds, not thousands.
	eps := 0
	res := analyzeEpisodes(snap)
	eps = res
	if eps < 80 || eps > 600 {
		t.Fatalf("episode estimate %d out of realistic band (want ~hundreds)", eps)
	}
}

func analyzeEpisodes(snap *Snapshot) int {
	// Light count: contiguous firing runs per series.
	n := 0
	for _, s := range snap.Series {
		if s.Metric["alertstate"] != "firing" && s.Metric["alertstate"] != "" {
			if s.Metric["alertstate"] == "pending" {
				continue
			}
		}
		if s.Metric["alertstate"] == "pending" {
			continue
		}
		if len(s.Values) == 0 {
			continue
		}
		step := snap.Window.Step
		if step <= 0 {
			step = 2 * time.Minute
		}
		n++
		prev := s.Values[0].T
		for i := 1; i < len(s.Values); i++ {
			if s.Values[i].T.Sub(prev) > step*2 {
				n++
			}
			prev = s.Values[i].T
		}
	}
	return n
}
