package analyze

import (
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func TestSamplesToEpisodesMergesContiguous(t *testing.T) {
	step := time.Minute
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var samples []prom.Sample
	for i := 0; i < 5; i++ {
		samples = append(samples, prom.Sample{T: start.Add(time.Duration(i) * step), V: 1})
	}
	// gap
	for i := 10; i < 12; i++ {
		samples = append(samples, prom.Sample{T: start.Add(time.Duration(i) * step), V: 1})
	}
	eps := samplesToEpisodes(samples, step)
	if len(eps) != 2 {
		t.Fatalf("expected 2 episodes, got %d", len(eps))
	}
}

func TestBuildStatsFlappingAndAlwaysOn(t *testing.T) {
	end := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	start := end.Add(-24 * time.Hour)
	step := time.Minute

	var flap []prom.Sample
	for i := 0; i < 24; i++ {
		t0 := start.Add(time.Duration(i) * time.Hour)
		flap = append(flap, prom.Sample{T: t0, V: 1}, prom.Sample{T: t0.Add(step), V: 1}, prom.Sample{T: t0.Add(2 * step), V: 1})
	}
	var solid []prom.Sample
	for t0 := start; t0.Before(end); t0 = t0.Add(step) {
		solid = append(solid, prom.Sample{T: t0, V: 1})
	}

	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{Start: start, End: end, Step: step, AvailableStart: start},
		Rules: []prom.RuleGroup{{
			Name: "g",
			Rules: []prom.Rule{
				{Name: "FlapAlert", Type: "alerting"},
				{Name: "StuckAlert", Type: "alerting"},
			},
		}},
		Series: []prom.Series{
			{Metric: map[string]string{"alertname": "FlapAlert", "alertstate": "firing", "instance": "a"}, Values: flap},
			{Metric: map[string]string{"alertname": "StuckAlert", "alertstate": "firing", "instance": "b"}, Values: solid},
		},
	}
	stats := BuildStats(snap)
	by := map[string]AlertStats{}
	for _, s := range stats {
		by[s.AlertName] = s
	}
	if len(by["FlapAlert"].Episodes) < 20 {
		t.Fatalf("flap episodes=%d", len(by["FlapAlert"].Episodes))
	}
	if by["StuckAlert"].ShareFiring < 0.9 {
		t.Fatalf("stuck share=%v", by["StuckAlert"].ShareFiring)
	}
}

func TestSuggestForBacktest(t *testing.T) {
	st := AlertStats{
		AlertName: "X",
		Episodes:  make([]Episode, 0, 20),
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 20; i++ {
		s := start.Add(time.Duration(i) * time.Hour)
		st.Episodes = append(st.Episodes, Episode{Start: s, End: s.Add(3 * time.Minute)})
	}
	st.MedianDuration = 3 * time.Minute
	rec := SuggestFor(st, nil)
	if rec == nil {
		t.Fatal("expected recommendation")
	}
	if rec.EpisodesAfter >= rec.EpisodesBefore {
		t.Fatalf("expected reduction: before=%d after=%d suggested=%s", rec.EpisodesBefore, rec.EpisodesAfter, rec.SuggestedFor)
	}
}
