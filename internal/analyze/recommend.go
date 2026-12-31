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

const (
	minMaterialFrac = 0.20
	minMaterialAbs  = 3
	nearSilenceFrac = 0.90
)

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
	if s.EvalInterval > step {
		step = s.EvalInterval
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
		pendStart := f.Start
		pendDur := time.Duration(0)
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
			pendStart = pends[best].Start
			pendDur = f.Start.Sub(pendStart)
			if pendDur < 0 {
				pendDur = pends[best].Duration()
				pendStart = pends[best].Start
			}
		} else if existingFor > 0 {
			// No pending samples: condition was true for at least `for` before firing.
			pendDur = existingFor
			pendStart = f.Start.Add(-existingFor)
		}
		// Wall-clock pending→firing span is the condition window. samplesToEpisodes
		// pads End by one resolution tick past the last sample; undo that pad for
		// condition duration so raising `for` is not overestimated (MatRaiseFor).
		fireEnd := f.End
		if step > 0 && f.Duration() > step {
			fireEnd = f.End.Add(-step)
		} else if step > 0 && f.Duration() == step {
			// Single-sample firing: condition was true through the sample time,
			// not a full extra tick beyond it.
			fireEnd = f.Start
		}
		if fireEnd.Before(f.Start) {
			fireEnd = f.Start
		}
		fireDur := fireEnd.Sub(f.Start)
		cond := fireEnd.Sub(pendStart)
		if cond < pendDur+fireDur {
			cond = pendDur + fireDur
		}
		if existingFor > 0 && cond < existingFor+fireDur {
			cond = existingFor + fireDur
		}
		// Never claim condition shorter than the existing `for` once firing was observed.
		if existingFor > 0 && cond < existingFor {
			cond = existingFor
		}
		out = append(out, ConditionEpisode{
			Start:     pendStart,
			End:       fireEnd,
			Pending:   pendDur,
			Firing:    fireDur,
			Condition: cond,
		})
	}
	return out
}

// SuggestFor proposes a single `for` or `keep_firing_for` change based on
// condition durations / per-series gaps and backtests it.
func SuggestFor(s AlertStats, cfg *config.Config) *Recommendation {
	conds := BuildConditionEpisodes(s)
	if len(conds) < 3 {
		return nil
	}
	existingFor := time.Duration(0)
	if s.Rule != nil && s.Rule.Duration > 0 {
		existingFor = time.Duration(s.Rule.Duration * float64(time.Second))
	}
	eval := s.EvalInterval
	before := len(conds)

	durs := make([]time.Duration, 0, len(conds))
	for _, c := range conds {
		durs = append(durs, c.Condition)
	}

	forCand, forAfter, forOK := pickForCandidate(durs, existingFor, eval, 2*time.Hour)
	keepCand, keepAfter := suggestKeepFiring(s)

	forMaterial := forOK && isMaterial(before, forAfter)
	keepMaterial := keepCand > 0 && isMaterial(keepFiringCount(s, 0), keepAfter)
	if keepMaterial {
		// Re-base keep material check on condition/firing episode count `before`.
		keepMaterial = isMaterial(before, keepAfter)
	}

	// Near-silence via for: prefer keep if it helps, else warn without a for patch.
	if forOK {
		removed := before - forAfter
		if before > 0 && float64(removed)/float64(before) >= nearSilenceFrac {
			if keepMaterial {
				return keepOnlyRecommendation(s, keepCand, before, keepAfter, forCand, forAfter, true)
			}
			return silenceWarning(before, forAfter, forCand)
		}
	}

	switch {
	case forMaterial && keepMaterial:
		// Pick the single change that removes more episodes.
		forRemoved := before - forAfter
		keepRemoved := before - keepAfter
		if keepRemoved > forRemoved {
			return keepOnlyRecommendation(s, keepCand, before, keepAfter, 0, 0, false)
		}
		return forOnlyRecommendation(existingFor, forCand, before, forAfter)
	case keepMaterial:
		return keepOnlyRecommendation(s, keepCand, before, keepAfter, 0, 0, false)
	case forMaterial:
		return forOnlyRecommendation(existingFor, forCand, before, forAfter)
	default:
		if forOK && before-forAfter > 0 && float64(before-forAfter)/float64(before) >= nearSilenceFrac {
			return silenceWarning(before, forAfter, forCand)
		}
		return nil
	}
}

func isMaterial(before, after int) bool {
	if before <= 0 || after >= before {
		return false
	}
	removed := before - after
	if removed < minMaterialAbs {
		return false
	}
	return float64(removed)/float64(before) >= minMaterialFrac
}

func forOnlyRecommendation(existingFor, suggested time.Duration, before, after int) *Recommendation {
	delay := suggested - existingFor
	if delay < 0 {
		delay = 0
	}
	headline := fmt.Sprintf("Set `for: %s` — %d → %d episodes; +%s detection delay",
		formatPromDuration(suggested), before, after, formatPromDuration(delay))
	details := fmt.Sprintf("Was `for: %s`. Backtest uses reconstructed condition duration (pending+firing).", formatPromDuration(existingFor))
	return &Recommendation{
		Summary:             headline + ". " + details,
		Headline:            headline,
		Details:             details,
		SuggestedFor:        suggested,
		SuggestedForHuman:   formatPromDuration(suggested),
		EpisodesBefore:      before,
		EpisodesAfter:       after,
		DetectionDelay:      delay,
		DetectionDelayHuman: formatPromDuration(delay),
		Honest:              "Backtest uses reconstructed condition duration (pending+firing, or existing for+firing when pending is absent). Sampled ALERTS data can under/over-count brief flaps.",
		YAMLSnippet:         fmt.Sprintf("for: %s", formatPromDuration(suggested)),
	}
}

func keepOnlyRecommendation(s AlertStats, keep time.Duration, before, after int, silencedFor time.Duration, silencedAfter int, nearSilence bool) *Recommendation {
	holdNote := keepHoldWarning(s, keep)
	headline := fmt.Sprintf("Set `keep_firing_for: %s` — %d → %d episodes", formatPromDuration(keep), before, after)
	details := "Merges short recoveries within each label set, then sums."
	if nearSilence && silencedFor > 0 {
		headline = fmt.Sprintf("Prefer `keep_firing_for: %s` (%d → %d); raising `for` would silence ≥90%% of episodes",
			formatPromDuration(keep), before, after)
		details = fmt.Sprintf("Raising `for` to %s would leave only %d of %d episodes. That is not a win — merge short recoveries with keep_firing_for (per label set).",
			formatPromDuration(silencedFor), silencedAfter, before)
	}
	if holdNote != "" {
		details += " " + holdNote
	}
	return &Recommendation{
		Summary:             headline + ". " + details,
		Headline:            headline,
		Details:             details,
		SuggestedKeep:       keep,
		SuggestedKeepHuman:  formatPromDuration(keep),
		EpisodesBefore:      before,
		EpisodesAfter:       after,
		DetectionDelay:      0,
		DetectionDelayHuman: "0s (keep_firing_for does not delay first fire)",
		Honest:              "keep_firing_for is applied per label set. Sampled ALERTS data is approximate.",
		YAMLSnippet:         fmt.Sprintf("keep_firing_for: %s", formatPromDuration(keep)),
		SilencesAll:         nearSilence,
	}
}

func silenceWarning(before, after int, suggested time.Duration) *Recommendation {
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

// keepHoldWarning notes when keep_firing_for would hold an alert across long gaps.
func keepHoldWarning(s AlertStats, keep time.Duration) string {
	if keep <= 0 {
		return ""
	}
	raw := conditionEpisodesForKeep(s, existingForOf(s), existingKeepOf(s))
	maxGap := time.Duration(0)
	for _, g := range gapsFromLabelSets(raw) {
		if g <= keep && g > maxGap {
			maxGap = g
		}
	}
	if maxGap >= 12*time.Hour {
		return fmt.Sprintf("Warning: this keep_firing_for merges recoveries up to %s — the alert may stay firing for many hours after the condition clears.", HumanDuration(maxGap))
	}
	if keep >= 2*time.Hour {
		return fmt.Sprintf("Warning: keep_firing_for %s holds the alert long after recovery.", formatPromDuration(keep))
	}
	return ""
}

func pickForCandidate(durs []time.Duration, existingFor, evalInterval, capFor time.Duration) (time.Duration, int, bool) {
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
	// Track the smallest near-silence candidate so SuggestFor can warn.
	var silenceCand time.Duration
	silenceAfter := before
	for _, c := range cands {
		if c <= existingFor || c > capFor {
			continue
		}
		// Never suggest `for` below the rule evaluation interval.
		if evalInterval > 0 && c < evalInterval {
			continue
		}
		after := backtestFor(durs, c)
		if after >= before {
			continue
		}
		removed := before - after
		if float64(removed)/float64(before) >= nearSilenceFrac {
			if silenceCand == 0 || c < silenceCand {
				silenceCand = c
				silenceAfter = after
			}
			continue
		}
		if after <= 0 {
			continue
		}
		if !isMaterial(before, after) {
			continue
		}
		// Prefer the smallest material for that still removes shorts and keeps longs.
		if !found || c < best {
			best = c
			bestAfter = after
			found = true
		}
	}
	if found {
		return best, bestAfter, true
	}
	if silenceCand > 0 {
		return silenceCand, silenceAfter, true
	}
	return 0, before, false
}

func existingKeepOf(s AlertStats) time.Duration {
	if s.Rule == nil || s.Rule.KeepFiring <= 0 {
		return 0
	}
	return time.Duration(s.Rule.KeepFiring * float64(time.Second))
}

func existingForOf(s AlertStats) time.Duration {
	if s.Rule == nil || s.Rule.Duration <= 0 {
		return 0
	}
	return time.Duration(s.Rule.Duration * float64(time.Second))
}

func suggestKeepFiring(s AlertStats) (time.Duration, int) {
	existingKeep := existingKeepOf(s)
	existingFor := existingForOf(s)
	// ALERTS firing windows already include keep_firing_for (and start after `for`).
	// Strip those extensions so gap/backtest math uses the raw condition timeline.
	raw := conditionEpisodesForKeep(s, existingFor, existingKeep)
	before := countLabelSetEpisodes(raw)
	if before == 0 {
		before = len(s.Episodes)
	}
	gaps := gapsFromLabelSets(raw)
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
	// Never recommend a weaker (or equal) keep than the rule already has.
	if keep <= existingKeep {
		return 0, before
	}
	after := keepFiringCountRaw(raw, keep)
	if after >= before {
		return 0, before
	}
	return keep, after
}

// conditionEpisodesForKeep reconstructs approximate condition-true windows from
// observed ALERTS firing episodes by removing existing for/keep extensions.
func conditionEpisodesForKeep(s AlertStats, existingFor, existingKeep time.Duration) []LabelSetStats {
	if len(s.LabelSets) == 0 {
		return []LabelSetStats{{Episodes: stripForKeep(s.Episodes, existingFor, existingKeep)}}
	}
	out := make([]LabelSetStats, 0, len(s.LabelSets))
	for _, ls := range s.LabelSets {
		out = append(out, LabelSetStats{
			Labels:   ls.Labels,
			Episodes: stripForKeep(ls.Episodes, existingFor, existingKeep),
			Pending:  ls.Pending,
		})
	}
	return out
}

// stripForKeep shrinks each firing episode toward the underlying condition window:
// start moves back by existing `for` (pending), end moves back by existing keep.
func stripForKeep(eps []Episode, existingFor, existingKeep time.Duration) []Episode {
	if existingFor <= 0 && existingKeep <= 0 {
		return append([]Episode(nil), eps...)
	}
	out := make([]Episode, 0, len(eps))
	for _, e := range eps {
		start := e.Start
		if existingFor > 0 {
			start = e.Start.Add(-existingFor)
		}
		end := e.End
		if existingKeep > 0 {
			end = e.End.Add(-existingKeep)
		}
		if !end.After(start) {
			// Keep consumed the whole observed fire; condition ended near fire start.
			end = e.Start
			if end.Before(start) {
				end = start
			}
		}
		out = append(out, Episode{Start: start, End: end})
	}
	return out
}

func gapsFromLabelSets(sets []LabelSetStats) []time.Duration {
	var gaps []time.Duration
	for _, ls := range sets {
		gaps = append(gaps, interEpisodeGaps(ls.Episodes)...)
	}
	return gaps
}

func countLabelSetEpisodes(sets []LabelSetStats) int {
	n := 0
	for _, ls := range sets {
		n += len(ls.Episodes)
	}
	return n
}

func keepFiringCountRaw(sets []LabelSetStats, keep time.Duration) int {
	n := 0
	for _, ls := range sets {
		if keep <= 0 {
			n += len(ls.Episodes)
			continue
		}
		n += backtestKeepFiring(ls.Episodes, keep)
	}
	return n
}

// keepFiringCount merges gaps within each label set, then sums. Prometheus
// applies keep_firing_for per series, not across instances.
// When the rule already has keep/`for`, counts are computed on stripped
// condition windows so candidates are not evaluated against already-extended ALERTS.
func keepFiringCount(s AlertStats, keep time.Duration) int {
	raw := conditionEpisodesForKeep(s, existingForOf(s), existingKeepOf(s))
	return keepFiringCountRaw(raw, keep)
}

func backtestFor(conditionDurs []time.Duration, forDur time.Duration) int {
	n := 0
	for _, d := range conditionDurs {
		// Prometheus fires once the condition has been continuously true for
		// at least `for` (discrete eval: elapsed >= for). Use >= not >.
		if d >= forDur {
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
