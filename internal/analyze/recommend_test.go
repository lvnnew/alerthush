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
	if rec.SilencesAll && rec.SuggestedFor > 0 && rec.SuggestedFor <= 5*time.Minute {
		t.Fatalf("must not treat silencing all as a win with for<=5m: %#v", rec)
	}
	if rec.SilencesAll && rec.YAMLSnippet != "" && rec.SuggestedKeep == 0 {
		t.Fatalf("silencing recommendation must not include a for snippet: %#v", rec)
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
	// Mix of short (condition 3m) and long (condition 21m) episodes.
	for i := 0; i < 20; i++ {
		s := start.Add(time.Duration(i) * time.Hour)
		fire := 2 * time.Minute
		if i%4 == 0 {
			fire = 20 * time.Minute
		}
		st.LabelSets = append(st.LabelSets, LabelSetStats{
			Episodes: []Episode{{Start: s.Add(time.Minute), End: s.Add(time.Minute + fire)}},
			Pending:  []Episode{{Start: s, End: s.Add(time.Minute)}},
		})
		st.Episodes = append(st.Episodes, Episode{Start: s.Add(time.Minute), End: s.Add(time.Minute + fire)})
	}
	st.MedianDuration = 2 * time.Minute
	rec := SuggestFor(st, nil)
	if rec == nil {
		t.Fatal("expected rec")
	}
	if rec.SilencesAll {
		t.Fatalf("mixed durations should yield a real for win, got %#v", rec)
	}
	if rec.SuggestedFor <= time.Minute {
		t.Fatalf("suggested %s", rec.SuggestedFor)
	}
	if rec.EpisodesAfter >= rec.EpisodesBefore || rec.EpisodesAfter == 0 {
		t.Fatalf("expected partial reduction before=%d after=%d suggested=%s", rec.EpisodesBefore, rec.EpisodesAfter, rec.SuggestedFor)
	}
	if !isMaterial(rec.EpisodesBefore, rec.EpisodesAfter) {
		t.Fatalf("recommendation must be material: %#v", rec)
	}
	if rec.SuggestedKeep != 0 {
		t.Fatalf("single-change reco must not also set keep: %#v", rec)
	}
	if rec.DetectionDelay <= 0 {
		t.Fatal("expected detection delay trade-off")
	}
}

func TestSuggestForRejectsTinyReduction(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := AlertStats{AlertName: "Tiny", Rule: &prom.Rule{Duration: 0}, Step: time.Minute}
	// 100 episodes of 10m — raising for to 1m removes nothing meaningful.
	for i := 0; i < 100; i++ {
		s := start.Add(time.Duration(i) * time.Hour)
		st.Episodes = append(st.Episodes, Episode{Start: s, End: s.Add(10 * time.Minute)})
		st.LabelSets = append(st.LabelSets, LabelSetStats{
			Episodes: []Episode{{Start: s, End: s.Add(10 * time.Minute)}},
		})
	}
	rec := SuggestFor(st, nil)
	if rec != nil && rec.SuggestedFor > 0 && !isMaterial(rec.EpisodesBefore, rec.EpisodesAfter) {
		t.Fatalf("tiny for reduction must not be suggested: %#v", rec)
	}
}

func TestMatRaiseForConditionBacktest(t *testing.T) {
	// Existing for=1m; irregular condition windows (like harness MatRaiseFor).
	// Mix of ~90s–180s conditions: for=2m removes shorts, keeps longs — not 0.
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := AlertStats{
		AlertName:    "MatRaiseFor",
		Rule:         &prom.Rule{Duration: 60},
		Step:         time.Minute,
		EvalInterval: time.Minute,
	}
	// 40 short (~90s condition → fire after 1m for ~30s) + 34 long (~180s).
	conds := make([]time.Duration, 0, 74)
	for i := 0; i < 40; i++ {
		conds = append(conds, 90*time.Second)
	}
	for i := 0; i < 34; i++ {
		conds = append(conds, 180*time.Second)
	}
	for i, cond := range conds {
		s := start.Add(time.Duration(i) * 90 * time.Minute)
		pend := Episode{Start: s, End: s.Add(time.Minute)}
		fireEnd := s.Add(cond)
		if fireEnd.Before(pend.End) || fireEnd.Equal(pend.End) {
			fireEnd = pend.End.Add(30 * time.Second)
		}
		fire := Episode{Start: pend.End, End: fireEnd}
		inst := "db0"
		if i%2 == 1 {
			inst = "db1"
		}
		st.Episodes = append(st.Episodes, fire)
		st.LabelSets = append(st.LabelSets, LabelSetStats{
			Labels:   map[string]string{"instance": inst},
			Episodes: []Episode{fire},
			Pending:  []Episode{pend},
		})
	}
	rec := SuggestFor(st, nil)
	if rec == nil {
		t.Fatal("expected material for recommendation")
	}
	if rec.SilencesAll || rec.EpisodesAfter == 0 {
		t.Fatalf("MatRaiseFor must not predict total silence: %#v", rec)
	}
	if rec.SuggestedFor != 2*time.Minute {
		t.Fatalf("suggested for=%s want 2m", rec.SuggestedFor)
	}
	// Shorts (~90s) drop; longs (~180s) remain → ~34 after.
	if rec.EpisodesBefore != 74 {
		t.Fatalf("before=%d want 74", rec.EpisodesBefore)
	}
	if rec.EpisodesAfter < 30 || rec.EpisodesAfter > 40 {
		t.Fatalf("after=%d want ~34 (engine 74→56 band for mixed; this fixture ~34)", rec.EpisodesAfter)
	}
	if rec.SuggestedKeep != 0 {
		t.Fatalf("single-change must not also set keep: %#v", rec)
	}
}

func TestNearSilenceIsNotAWin(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := AlertStats{
		AlertName: "X",
		Rule:      &prom.Rule{Name: "X", Duration: 300},
		Step:      time.Minute,
	}
	for i := 0; i < 36; i++ {
		s := start.Add(time.Duration(i) * 2 * time.Hour)
		st.Episodes = append(st.Episodes, Episode{Start: s.Add(5 * time.Minute), End: s.Add(8 * time.Minute)})
		st.LabelSets = append(st.LabelSets, LabelSetStats{
			Episodes: []Episode{{Start: s.Add(5 * time.Minute), End: s.Add(8 * time.Minute)}},
			Pending:  []Episode{{Start: s, End: s.Add(5 * time.Minute)}},
		})
	}
	rec := SuggestFor(st, nil)
	if rec == nil {
		t.Fatal("expected recommendation")
	}
	if !rec.SilencesAll {
		t.Fatalf("≥90%% removal must be treated as silencing: %#v", rec)
	}
	if rec.SuggestedFor != 0 && rec.SuggestedKeep == 0 && rec.YAMLSnippet != "" {
		t.Fatalf("must not emit a silencing for snippet: %#v", rec)
	}
}

func TestKeepFiringDoesNotMergeAcrossLabelSets(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// Three pods, each with 5m fires every 5h. Interleaved, gaps look ~100m;
	// within a pod the gap is ~295m, so keep_firing_for 15m must not merge.
	st := AlertStats{AlertName: "GlobexPodRestarts", Step: time.Minute}
	for p := 0; p < 3; p++ {
		var eps []Episode
		t0 := start.Add(time.Duration(p) * 20 * time.Minute)
		for i := 0; i < 8; i++ {
			s := t0.Add(time.Duration(i) * 5 * time.Hour)
			e := Episode{Start: s, End: s.Add(5 * time.Minute)}
			eps = append(eps, e)
			st.Episodes = append(st.Episodes, e)
		}
		st.LabelSets = append(st.LabelSets, LabelSetStats{
			Labels:   map[string]string{"pod": string(rune('a' + p))},
			Episodes: eps,
		})
	}
	if n := keepFiringCount(st, 15*time.Minute); n != 24 {
		t.Fatalf("per-series keep_firing_for 15m: got %d want 24 (no merge)", n)
	}
	if mixed := backtestKeepFiring(st.Episodes, 15*time.Minute); mixed == 24 {
		t.Fatal("concatenated backtest should have merged interleaved series; fixture is wrong")
	}
	keep, after := suggestKeepFiring(st)
	if keep != 0 || after != 24 {
		t.Fatalf("should not suggest keep_firing_for across pods: keep=%s after=%d", keep, after)
	}
}

func TestKeepFiringMergesWithinSeries(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := AlertStats{AlertName: "Burst", Step: time.Minute}
	for p := 0; p < 2; p++ {
		var eps []Episode
		base := start.Add(time.Duration(p) * 10 * time.Minute)
		// burst of 3 fires with 3m recoveries, then a long quiet gap
		for b := 0; b < 4; b++ {
			t0 := base.Add(time.Duration(b) * 4 * time.Hour)
			for i := 0; i < 3; i++ {
				s := t0.Add(time.Duration(i) * 8 * time.Minute)
				e := Episode{Start: s, End: s.Add(5 * time.Minute)}
				eps = append(eps, e)
				st.Episodes = append(st.Episodes, e)
			}
		}
		st.LabelSets = append(st.LabelSets, LabelSetStats{Episodes: eps})
	}
	before := keepFiringCount(st, 0)
	keep, after := suggestKeepFiring(st)
	if keep <= 0 {
		t.Fatal("expected keep_firing_for for short in-series recoveries")
	}
	if after >= before {
		t.Fatalf("expected merge within series: %d → %d keep=%s", before, after, keep)
	}
	// 2 pods × 4 bursts = 8 merged episodes if each burst collapses.
	if after != 8 {
		t.Fatalf("after=%d want 8 (bursts merged per series)", after)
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

func TestFreshHasKeepNeverWeaker(t *testing.T) {
	// Rule already has keep=5m; condition 4m on / 8m off → ALERTS fires ~9m with ~3m gaps.
	// Old bug: suggest keep=3m predicting 360→1; engine with keep=3m still gives 360.
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := AlertStats{
		AlertName: "FreshHasKeep",
		Rule:      &prom.Rule{Name: "FreshHasKeep", KeepFiring: 300}, // 5m
		Step:      time.Minute,
	}
	var eps []Episode
	for i := 0; i < 40; i++ {
		s := start.Add(time.Duration(i) * 12 * time.Minute)
		// Observed firing = condition 4m + keep 5m = 9m; gap to next = 3m.
		e := Episode{Start: s, End: s.Add(9 * time.Minute)}
		eps = append(eps, e)
	}
	st.Episodes = eps
	st.LabelSets = []LabelSetStats{{Labels: map[string]string{"queue": "jobs"}, Episodes: eps}}

	keep, after := suggestKeepFiring(st)
	if keep > 0 && keep <= 5*time.Minute {
		t.Fatalf("must not suggest keep ≤ existing 5m: keep=%s after=%d", keep, after)
	}
	// Stripped condition gaps are 8m → candidate may be 10m (merges) or none if capped.
	if keep > 0 {
		raw := conditionEpisodesForKeep(st, 0, 5*time.Minute)
		want := keepFiringCountRaw(raw, keep)
		if after != want {
			t.Fatalf("after=%d want %d on stripped timeline", after, want)
		}
		if after >= 40 {
			t.Fatalf("stronger keep should reduce episodes: keep=%s after=%d", keep, after)
		}
	}

	rec := SuggestFor(st, nil)
	if rec != nil && rec.SuggestedKeep > 0 && rec.SuggestedKeep <= 5*time.Minute {
		t.Fatalf("SuggestFor must not emit weaker keep: %#v", rec)
	}
	if rec != nil && rec.SuggestedKeep == 3*time.Minute {
		t.Fatal("regression: keep=3m was the false FreshHasKeep recommendation")
	}
}

func TestStripForKeepReconstructsGaps(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// Observed: fire 9m, gap 3m, fire 9m (from keep=5m on 4m/8m pattern).
	obs := []Episode{
		{Start: start, End: start.Add(9 * time.Minute)},
		{Start: start.Add(12 * time.Minute), End: start.Add(21 * time.Minute)},
	}
	raw := stripForKeep(obs, 0, 5*time.Minute)
	if len(raw) != 2 {
		t.Fatalf("raw=%v", raw)
	}
	if d := raw[0].Duration(); d != 4*time.Minute {
		t.Fatalf("cond duration=%s want 4m", d)
	}
	gap := raw[1].Start.Sub(raw[0].End)
	if gap != 8*time.Minute {
		t.Fatalf("raw gap=%s want 8m", gap)
	}
	// keep=3m on raw must NOT merge (8m > 3m).
	if n := backtestKeepFiring(raw, 3*time.Minute); n != 2 {
		t.Fatalf("keep=3m on raw: %d want 2", n)
	}
	// keep=10m merges.
	if n := backtestKeepFiring(raw, 10*time.Minute); n != 1 {
		t.Fatalf("keep=10m on raw: %d want 1", n)
	}
}

func TestExistingForAndKeepStrip(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// for=1m, keep=3m, condition 6m on / 9m off.
	// fire starts after 1m pending; fire duration ≈ 5m + 3m keep = 8m; observed gap ≈ 9-3+1?
	// fireEnd = condEnd+keep; nextFireStart = nextCondStart+for
	// observed gap = (nextCondStart+for) - (condEnd+keep) = off + for - keep = 9+1-3 = 7m
	obs := []Episode{
		{Start: start.Add(time.Minute), End: start.Add(9 * time.Minute)},
		{Start: start.Add(16 * time.Minute), End: start.Add(24 * time.Minute)},
	}
	raw := stripForKeep(obs, time.Minute, 3*time.Minute)
	if len(raw) != 2 {
		t.Fatal(raw)
	}
	if raw[0].Start != start {
		t.Fatalf("start=%s want %s", raw[0].Start, start)
	}
	if raw[0].Duration() != 6*time.Minute {
		t.Fatalf("dur=%s", raw[0].Duration())
	}
	gap := raw[1].Start.Sub(raw[0].End)
	if gap != 9*time.Minute {
		t.Fatalf("gap=%s want 9m", gap)
	}
}
