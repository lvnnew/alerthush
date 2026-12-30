package analyze

import (
	"fmt"
	"math"
	"time"

	"github.com/lvnnew/alerthush/internal/config"
)

// Recommendation is a concrete, evidence-backed suggestion.
type Recommendation struct {
	Summary        string        `json:"summary"`
	SuggestedFor   time.Duration `json:"suggested_for,omitempty"`
	SuggestedKeep  time.Duration `json:"suggested_keep_firing_for,omitempty"`
	EpisodesBefore int           `json:"episodes_before,omitempty"`
	EpisodesAfter  int           `json:"episodes_after,omitempty"`
	Honest         string        `json:"honest"`
	YAMLSnippet    string        `json:"yaml_snippet,omitempty"`
}

// SuggestFor proposes a `for` / `keep_firing_for` based on episode durations and backtests it.
func SuggestFor(s AlertStats, cfg *config.Config) *Recommendation {
	if len(s.Episodes) < 3 {
		return nil
	}
	p := 0.75
	if cfg != nil && cfg.Thresholds.SuggestForPercentile > 0 {
		p = cfg.Thresholds.SuggestForPercentile
	}
	durs := make([]time.Duration, 0, len(s.Episodes))
	for _, e := range s.Episodes {
		durs = append(durs, e.Duration())
	}
	suggested := percentileDuration(durs, p)
	// For dense flapping, push suggestion above the common episode length so backtests show impact.
	if s.MedianDuration > 0 && suggested <= s.MedianDuration {
		suggested = s.MedianDuration + time.Minute
	}
	// Round up to a friendly duration.
	suggested = roundUpDuration(suggested)
	if suggested < time.Minute {
		suggested = time.Minute
	}
	if suggested > 2*time.Hour {
		suggested = 2 * time.Hour
	}

	// Backtest: count episodes that would still fire if each required `suggested` continuous breach.
	// Approximation: drop episodes shorter than suggested.
	after := 0
	for _, d := range durs {
		if d >= suggested {
			after++
		}
	}
	before := len(durs)
	// If still no reduction, step up one more friendly duration.
	if after == before && suggested < 2*time.Hour {
		suggested = roundUpDuration(suggested + time.Minute)
		after = 0
		for _, d := range durs {
			if d >= suggested {
				after++
			}
		}
	}

	keep := time.Duration(0)
	if s.MedianDuration < 5*time.Minute && before-after < before/2 {
		// Suggest a small keep_firing_for to reduce re-notifications on flapping recovery.
		keep = roundUpDuration(s.MedianDuration)
		if keep < 2*time.Minute {
			keep = 2 * time.Minute
		}
	}

	currentFor := time.Duration(0)
	if s.Rule != nil {
		currentFor = time.Duration(s.Rule.Duration * float64(time.Second))
	}
	if currentFor >= suggested && after == before {
		return nil
	}

	summary := fmt.Sprintf(
		"Set `for: %s` — backtest on sampled episodes: would have cut %d episodes to %d",
		formatPromDuration(suggested), before, after,
	)
	snippet := fmt.Sprintf("for: %s", formatPromDuration(suggested))
	if keep > 0 {
		summary += fmt.Sprintf("; consider `keep_firing_for: %s` to dampen recoveries", formatPromDuration(keep))
		snippet += fmt.Sprintf("\nkeep_firing_for: %s", formatPromDuration(keep))
	}

	return &Recommendation{
		Summary:        summary,
		SuggestedFor:   suggested,
		SuggestedKeep:  keep,
		EpisodesBefore: before,
		EpisodesAfter:  after,
		Honest:         "Backtest drops episodes whose observed duration is shorter than the suggested `for`. Sampled ALERTS data can under/over-count brief flaps.",
		YAMLSnippet:    snippet,
	}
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
	if d%time.Hour == 0 && d >= time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	sec := int(math.Ceil(d.Seconds()))
	return fmt.Sprintf("%ds", sec)
}
