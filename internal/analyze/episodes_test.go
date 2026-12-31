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
	eps := samplesToEpisodes(samples, step, 0)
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
	// Uniform short episodes: either silence warning or no material reco.
	if rec != nil && !rec.SilencesAll && rec.SuggestedFor > 0 && isMaterial(rec.EpisodesBefore, rec.EpisodesAfter) {
		t.Fatalf("uniform 3m episodes should not get a material for win: %#v", rec)
	}
}

func TestSamplesToEpisodesDoesNotGlueThreeSteps(t *testing.T) {
	// BUG-6: with step=1m, 5m on / 2m off must NOT merge into one episode.
	step := time.Minute
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var samples []prom.Sample
	// Two fires: [0..5m) and [7m..12m) — gap of 2m (= 2×step), old code glued.
	for i := 0; i < 5; i++ {
		samples = append(samples, prom.Sample{T: start.Add(time.Duration(i) * step), V: 1})
	}
	for i := 7; i < 12; i++ {
		samples = append(samples, prom.Sample{T: start.Add(time.Duration(i) * step), V: 1})
	}
	eps := samplesToEpisodes(samples, step, 0)
	if len(eps) != 2 {
		t.Fatalf("expected 2 episodes, got %d (%v)", len(eps), eps)
	}
}

func TestSamplesToEpisodesUsesEvalInterval(t *testing.T) {
	// Fine query step, slow eval: samples only at eval ticks must merge within interval.
	step := 15 * time.Second
	eval := 5 * time.Minute
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var samples []prom.Sample
	// One firing window: samples at 0, 5m, 10m (condition true ~15m), then gap, then 25m.
	for _, m := range []int{0, 5, 10, 25, 30} {
		samples = append(samples, prom.Sample{T: start.Add(time.Duration(m) * time.Minute), V: 1})
	}
	eps := samplesToEpisodes(samples, step, eval)
	if len(eps) != 2 {
		t.Fatalf("expected 2 episodes with eval=%s, got %d (%v)", eval, len(eps), eps)
	}
}

func TestMedianGapIgnoresCrossSeriesInterleaving(t *testing.T) {
	end := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	start := end.Add(-24 * time.Hour)
	step := time.Minute
	mk := func(offset time.Duration) []prom.Sample {
		var samples []prom.Sample
		for i := 0; i < 6; i++ {
			t0 := start.Add(offset + time.Duration(i)*4*time.Hour)
			for s := t0; s.Before(t0.Add(5 * time.Minute)); s = s.Add(step) {
				samples = append(samples, prom.Sample{T: s, V: 1})
			}
		}
		return samples
	}
	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{Start: start, End: end, Step: step, AvailableStart: start},
		Rules:  []prom.RuleGroup{{Name: "g", Rules: []prom.Rule{{Name: "Multi", Type: "alerting"}}}},
		Series: []prom.Series{
			{Metric: map[string]string{"alertname": "Multi", "alertstate": "firing", "route": "/a"}, Values: mk(0)},
			{Metric: map[string]string{"alertname": "Multi", "alertstate": "firing", "route": "/b"}, Values: mk(12 * time.Minute)},
		},
	}
	stats := BuildStats(snap)
	if len(stats) != 1 {
		t.Fatalf("stats=%d", len(stats))
	}
	// Within each route gaps are ~4h; interleaved they would look like ~7–12m.
	if stats[0].MedianGap < 3*time.Hour {
		t.Fatalf("median gap %s looks like cross-series mixing", stats[0].MedianGap)
	}
}
