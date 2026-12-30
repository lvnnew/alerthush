package analyze

import (
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/prom"
)

func TestSuggestForAccountsForExistingFor(t *testing.T) {
	// Rule for=5m; condition true 8m → 5m pending + 3m firing, 36 times.
	// Old bug: compared firing (3m) to for=5m → "cut 36 to 0".
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := AlertStats{
		AlertName: "X",
		Rule:      &prom.Rule{Name: "X", Duration: 300}, // 5m
		Step:      time.Minute,
	}
	for i := 0; i < 36; i++ {
		s := start.Add(time.Duration(i) * 2 * time.Hour)
		st.Episodes = append(st.Episodes, Episode{Start: s.Add(5 * time.Minute), End: s.Add(8 * time.Minute)})
		st.LabelSets = append(st.LabelSets, LabelSetStats{
			Labels:   map[string]string{"instance": "a"},
			Episodes: []Episode{{Start: s.Add(5 * time.Minute), End: s.Add(8 * time.Minute)}},
			Pending:  []Episode{{Start: s, End: s.Add(5 * time.Minute)}},
		})
	}
	st.MedianDuration = 3 * time.Minute
	rec := SuggestFor(st, nil)
	if rec == nil {
		t.Fatal("expected recommendation")
	}
	if rec.SilencesAll && rec.EpisodesAfter == 0 && rec.SuggestedFor <= 5*time.Minute {
		t.Fatalf("must not treat silencing all as a win with for<=5m: %#v", rec)
	}
	// Condition duration is 8m; suggesting >5m should keep some or explain short episodes.
	if rec.SuggestedFor > 0 && rec.SuggestedFor <= 5*time.Minute && !rec.SilencesAll {
		t.Fatalf("suggested for %s should be above existing 5m", rec.SuggestedFor)
	}
	if rec.EpisodesBefore != 36 {
		t.Fatalf("before=%d", rec.EpisodesBefore)
	}
	// With condition=8m, for=10m silences all — should flag SilencesAll or keep_firing_for path.
	if rec.EpisodesAfter == 0 && !rec.SilencesAll {
		t.Fatal("silencing all must set SilencesAll")
	}
}

func TestSuggestForRaisesAboveCurrent(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := AlertStats{
		AlertName: "Y",
		Rule:      &prom.Rule{Duration: 60}, // 1m existing
		Step:      time.Minute,
	}
	for i := 0; i < 20; i++ {
		s := start.Add(time.Duration(i) * time.Hour)
		// pending 1m + firing 10m = condition 11m
		st.LabelSets = append(st.LabelSets, LabelSetStats{
			Episodes: []Episode{{Start: s.Add(time.Minute), End: s.Add(11 * time.Minute)}},
			Pending:  []Episode{{Start: s, End: s.Add(time.Minute)}},
		})
		st.Episodes = append(st.Episodes, Episode{Start: s.Add(time.Minute), End: s.Add(11 * time.Minute)})
	}
	st.MedianDuration = 10 * time.Minute
	rec := SuggestFor(st, nil)
	if rec == nil {
		t.Fatal("expected rec")
	}
	if rec.SuggestedFor <= time.Minute {
		t.Fatalf("suggested %s", rec.SuggestedFor)
	}
	if rec.EpisodesAfter >= rec.EpisodesBefore {
		t.Fatalf("expected reduction before=%d after=%d suggested=%s", rec.EpisodesBefore, rec.EpisodesAfter, rec.SuggestedFor)
	}
	if rec.DetectionDelay <= 0 {
		t.Fatal("expected detection delay trade-off")
	}
}

func TestKeepFiringBacktest(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var eps []Episode
	// Three fires with 3m gaps — keep=5m merges to 1.
	eps = append(eps,
		Episode{Start: start, End: start.Add(5 * time.Minute)},
		Episode{Start: start.Add(8 * time.Minute), End: start.Add(12 * time.Minute)},
		Episode{Start: start.Add(15 * time.Minute), End: start.Add(20 * time.Minute)},
	)
	if n := backtestKeepFiring(eps, 5*time.Minute); n != 1 {
		t.Fatalf("got %d", n)
	}
	if n := backtestKeepFiring(eps, time.Minute); n != 3 {
		t.Fatalf("got %d", n)
	}
}
