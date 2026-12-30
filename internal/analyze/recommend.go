package analyze

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/lvnnew/alerthush/internal/config"
)

// Recommendation is a concrete, evidence-backed suggestion.
type Recommendation struct {
	Summary             string        `json:"summary"`
	Headline            string        `json:"headline,omitempty"`
	Details             string        `json:"details,omitempty"`
	SuggestedFor        time.Duration `json:"suggested_for_ns,omitempty"`
	SuggestedForHuman   string        `json:"suggested_for,omitempty"`
	SuggestedKeep       time.Duration `json:"suggested_keep_firing_for_ns,omitempty"`
	SuggestedKeepHuman  string        `json:"suggested_keep_firing_for,omitempty"`
	EpisodesBefore      int           `json:"episodes_before,omitempty"`
	EpisodesAfter       int           `json:"episodes_after,omitempty"`
	DetectionDelay      time.Duration `json:"detection_delay_ns,omitempty"`
	DetectionDelayHuman string        `json:"detection_delay,omitempty"`
	Honest              string        `json:"honest"`
	YAMLSnippet         string        `json:"yaml_snippet,omitempty"`
	SilencesAll         bool          `json:"silences_all,omitempty"`
}

// ConditionEpisode is one reconstructed condition-true window (pending + firing).
type ConditionEpisode struct {
	Start     time.Time
	End       time.Time
	Pending   time.Duration
	Firing    time.Duration
	Condition time.Duration // pending + firing; approx of how long expr was true
}

func (e ConditionEpisode) Duration() time.Duration { return e.Condition }

// BuildConditionEpisodes reconstructs how long the alerting condition was true.
// ALERTS only exposes pending/firing; when pending is missing we add the rule's
// existing `for` onto observed firing duration as a lower bound on condition time.
func BuildConditionEpisodes(s AlertStats) []ConditionEpisode {
	existingFor := time.Duration(0)
	if s.Rule != nil && s.Rule.Duration > 0 {
		existingFor = time.Duration(s.Rule.Duration * float64(time.Second))
	}
	step := s.Step
	if step <= 0 {
		step = time.Minute
	}

	var out []ConditionEpisode
	// Prefer per-label-set reconstruction so pending can attach to the right firing.
	if len(s.LabelSets) > 0 {
		for _, ls := range s.LabelSets {
			out = append(out, conditionFromLabelSet(ls, existingFor, step)...)
		}
	} else {
		out = conditionFromLabelSet(LabelSetStats{Episodes: s.Episodes}, existingFor, step)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}

func conditionFromLabelSet(ls LabelSetStats, existingFor, step time.Duration) []ConditionEpisode {
	fires := append([]Episode(nil), ls.Episodes...)
	pends := append([]Episode(nil), ls.Pending...)
	sort.Slice(fires, func(i, j int) bool { return fires[i].Start.Before(fires[j].Start) })
	sort.Slice(pends, func(i, j int) bool { return pends[i].Start.Before(pends[j].Start) })

	usedPend := make([]bool, len(pends))
	var out []ConditionEpisode
	for _, f := range fires {
		var pendDur time.Duration
		pendStart := f.Start
		// Attach the latest pending that ends near this firing start.
		best := -1
		for i, p := range pends {
			if usedPend[i] {
				continue
			}
			if p.End.After(f.Start.Add(step * 2)) {
				continue
			}
			if p.End.Before(f.Start.Add(-10 * time.Minute)) {
				continue
			}
			best = i
		}
		if best >= 0 {
			usedPend[best] = true
			pendDur = pends[best].Duration()
			pendStart = pends[best].Start
		} else if existingFor > 0 {
			// No pending samples: condition was true for at least `for` before firing.
			pendDur = existingFor
			pendStart = f.Start.Add(-existingFor)
		}
		cond := pendDur + f.Duration()
		out = append(out, ConditionEpisode{
			Start:     pendStart,
			End:       f.End,
			Pending:   pendDur,
			Firing:    f.Duration(),
			Condition: cond,
		})
	}
	return out
}

// SuggestFor proposes a `for` / `keep_firing_for` based on condition durations and backtests it.
func SuggestFor(s AlertStats, cfg *config.Config) *Recommendation {
	conds := BuildConditionEpisodes(s)
	if len(conds) < 3 {
		return nil
	}
	existingFor := time.Duration(0)
	if s.Rule != nil && s.Rule.Duration > 0 {
		existingFor = time.Duration(s.Rule.Duration * float64(time.Second))
	}
	p := 0.75
	if cfg != nil && cfg.Thresholds.SuggestForPercentile > 0 {
		p = cfg.Thresholds.SuggestForPercentile
	}

	durs := make([]time.Duration, 0, len(conds))
	for _, c := range conds {
		durs = append(durs, c.Condition)
	}
	before := len(durs)

	// Candidate must be strictly above the current `for`.
	raw := percentileDuration(durs, p)
	suggested := roundUpDuration(raw)
	if suggested <= existingFor {
		suggested = roundUpDuration(existingFor + time.Minute)
	}
	if suggested < time.Minute {
		suggested = time.Minute
	}
	capFor := 2 * time.Hour
	if suggested > capFor {
		suggested = capFor
	}

	// Prefer a rounded `for` that removes shorts but keeps long episodes.
	after := backtestFor(durs, suggested)
	if picked, afterPick, ok := pickForCandidate(durs, existingFor, capFor); ok {
		suggested = picked
		after = afterPick
	}

	keep, keepAfter := suggestKeepFiring(s)
	removed := before - after
	nearSilence := before > 0 && float64(removed)/float64(before) >= 0.90

	if nearSilence {
		if keep > 0 && keepAfter < before {
			headline := fmt.Sprintf("Prefer `keep_firing_for: %s` (%d → %d); raising `for` would silence ≥90%% of episodes",
				formatPromDuration(keep), before, keepAfter)
			details := fmt.Sprintf("Raising `for` to %s would leave only %d of %d episodes. That is not a win — review the threshold, or merge short recoveries with keep_firing_for (evaluated per label set).",
				formatPromDuration(suggested), after, before)
			return &Recommendation{
				Summary:             headline + ". " + details,
				Headline:            headline,
				Details:             details,
				SuggestedKeep:       keep,
				SuggestedKeepHuman:  formatPromDuration(keep),
				EpisodesBefore:      before,
				EpisodesAfter:       keepAfter,
				DetectionDelay:      0,
				DetectionDelayHuman: "0s (keep_firing_for does not delay first fire)",
				Honest:              "Condition duration ≈ pending+firing (or existing for+firing when pending samples are missing). keep_firing_for is applied per label set. Sampled ALERTS data is approximate.",
				YAMLSnippet:         fmt.Sprintf("keep_firing_for: %s", formatPromDuration(keep)),
				SilencesAll:         true,
			}
		}
		headline := fmt.Sprintf("Raising `for` to %s would silence ≥90%% of episodes (%d → %d) — review the threshold",
			formatPromDuration(suggested), before, after)
		details := "Near-total silencing is not a noise win. Adjust the expression/threshold, or use keep_firing_for when recoveries are short within a series."
		return &Recommendation{
			Summary:        headline + ". " + details,
			Headline:       headline,
			Details:        details,
			EpisodesBefore: before,
			EpisodesAfter:  after,
			Honest:         "Condition duration reconstructed from ALERTS pending+firing samples (or existing for + firing). Sampled data is approximate.",
			SilencesAll:    true,
		}
	}

	delay := suggested - existingFor
	if delay < 0 {
		delay = 0
	}
	headline := fmt.Sprintf("Set `for: %s` — %d → %d episodes; +%s detection delay",
		formatPromDuration(suggested), before, after, formatPromDuration(delay))
	details := fmt.Sprintf("Was `for: %s`. Backtest uses reconstructed condition duration (pending+firing).", formatPromDuration(existingFor))
	snippet := fmt.Sprintf("for: %s", formatPromDuration(suggested))
	if keep > 0 && keepAfter < before {
		details += fmt.Sprintf(" Optional `keep_firing_for: %s` merges short recoveries per series (%d → %d firing episodes).",
			formatPromDuration(keep), before, keepAfter)
		snippet += fmt.Sprintf("\nkeep_firing_for: %s", formatPromDuration(keep))
	} else {
		keep = 0
	}

	return &Recommendation{
		Summary:             headline + ". " + details,
		Headline:            headline,
		Details:             details,
		SuggestedFor:        suggested,
		SuggestedForHuman:   formatPromDuration(suggested),
		SuggestedKeep:       keep,
		SuggestedKeepHuman:  formatPromDuration(keep),
		EpisodesBefore:      before,
		EpisodesAfter:       after,
		DetectionDelay:      delay,
		DetectionDelayHuman: formatPromDuration(delay),
		Honest:              "Backtest uses reconstructed condition duration (pending+firing, or existing for+firing when pending is absent). keep_firing_for merges gaps within each label set, then sums. Sampled ALERTS data can under/over-count brief flaps.",
		YAMLSnippet:         snippet,
	}
}

func pickForCandidate(durs []time.Duration, existingFor, capFor time.Duration) (time.Duration, int, bool) {
	before := len(durs)
	if before == 0 {
		return 0, 0, false
	}
	cands := []time.Duration{
		time.Minute, 2 * time.Minute, 3 * time.Minute, 5 * time.Minute,
		10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour,
	}
	var best time.Duration
	bestAfter := before
	found := false
	for _, c := range cands {
		if c <= existingFor || c > capFor {
			continue
		}
		after := backtestFor(durs, c)
		if after <= 0 || after >= before {
			continue
		}
		removed := before - after
		if float64(removed)/float64(before) >= 0.90 {
			continue
		}
		// Prefer the smallest for that still removes some shorts and keeps longs.
		if !found || c < best {
			best = c
			bestAfter = after
			found = true
		}
	}
	return best, bestAfter, found
}

func suggestKeepFiring(s AlertStats) (time.Duration, int) {
	gaps := labelSetGaps(s)
	before := keepFiringCount(s, 0)
	if before == 0 {
		before = len(s.Episodes)
	}
	if len(gaps) < 2 {
		return 0, before
	}
	medGap := percentileDuration(gaps, 0.5)
	if medGap <= 0 || medGap > 15*time.Minute {
		return 0, before
	}
	keep := roundUpDuration(medGap)
	if keep < 2*time.Minute {
		keep = 2 * time.Minute
	}
	if keep > 30*time.Minute {
		keep = 30 * time.Minute
	}
	after := keepFiringCount(s, keep)
	if after >= before {
		return 0, before
	}
	return keep, after
}

func labelSetGaps(s AlertStats) []time.Duration {
	if len(s.LabelSets) == 0 {
		return interEpisodeGaps(s.Episodes)
	}
	var gaps []time.Duration
	for _, ls := range s.LabelSets {
		gaps = append(gaps, interEpisodeGaps(ls.Episodes)...)
	}
	return gaps
}

// keepFiringCount merges gaps within each label set, then sums. Prometheus
// applies keep_firing_for per series, not across instances.
func keepFiringCount(s AlertStats, keep time.Duration) int {
	if len(s.LabelSets) == 0 {
		if keep <= 0 {
			return len(s.Episodes)
		}
		return backtestKeepFiring(s.Episodes, keep)
	}
	n := 0
	for _, ls := range s.LabelSets {
		if keep <= 0 {
			n += len(ls.Episodes)
			continue
		}
		n += backtestKeepFiring(ls.Episodes, keep)
	}
	return n
}

func backtestFor(conditionDurs []time.Duration, forDur time.Duration) int {
	n := 0
	for _, d := range conditionDurs {
		if d > forDur {
			n++
		}
	}
	return n
}

// backtestKeepFiring merges firing episodes separated by gaps < keep into one.
func backtestKeepFiring(eps []Episode, keep time.Duration) int {
	if len(eps) == 0 {
		return 0
	}
	cp := append([]Episode(nil), eps...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].Start.Before(cp[j].Start) })
	merged := 1
	end := cp[0].End
	for i := 1; i < len(cp); i++ {
		gap := cp[i].Start.Sub(end)
		if gap <= keep {
			if cp[i].End.After(end) {
				end = cp[i].End
			}
			continue
		}
		merged++
		end = cp[i].End
	}
	return merged
}

func interEpisodeGaps(eps []Episode) []time.Duration {
	if len(eps) < 2 {
		return nil
	}
	cp := append([]Episode(nil), eps...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].Start.Before(cp[j].Start) })
	var gaps []time.Duration
	for i := 1; i < len(cp); i++ {
		g := cp[i].Start.Sub(cp[i-1].End)
		if g > 0 {
			gaps = append(gaps, g)
		}
	}
	return gaps
}

func roundUpDuration(d time.Duration) time.Duration {
	if d <= 0 {
		return time.Minute
	}
	candidates := []time.Duration{
		time.Minute,
		2 * time.Minute,
		3 * time.Minute,
		5 * time.Minute,
		10 * time.Minute,
		15 * time.Minute,
		30 * time.Minute,
		time.Hour,
		2 * time.Hour,
	}
	for _, c := range candidates {
		if d <= c {
			return c
		}
	}
	return candidates[len(candidates)-1]
}

func formatPromDuration(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	if d%time.Hour == 0 && d >= time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	sec := int(math.Ceil(d.Seconds()))
	return fmt.Sprintf("%ds", sec)
}

// HumanDuration formats a duration as "13d 12h", "2h 5m", etc.
func HumanDuration(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	sign := ""
	if d < 0 {
		sign = "-"
		d = -d
	}
	days := int(d / (24 * time.Hour))
	d -= time.Duration(days) * 24 * time.Hour
	hours := int(d / time.Hour)
	d -= time.Duration(hours) * time.Hour
	mins := int(d / time.Minute)
	secs := int((d % time.Minute) / time.Second)
	var parts []string
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if mins > 0 && days == 0 {
		parts = append(parts, fmt.Sprintf("%dm", mins))
	}
	if len(parts) == 0 {
		parts = append(parts, fmt.Sprintf("%ds", secs))
	}
	out := parts[0]
	if len(parts) > 1 {
		out += " " + parts[1]
	}
	return sign + out
}

// Plural returns singular or plural word.
func Plural(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}
