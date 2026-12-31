package snapshot

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/version"
)

// ScanOptions controls live collection.
type ScanOptions struct {
	URL    string
	Window time.Duration
	Step   time.Duration
	Auth   prom.AuthConfig
	Gentle time.Duration
	// RulesURL is an optional alternate base URL for /api/v1/rules
	// (e.g. vmalert when metrics come from VictoriaMetrics).
	RulesURL string
	// SkipMetricCheck skips probing whether rule metrics exist.
	SkipMetricCheck bool
	// MaxMetricProbes bounds how many distinct metrics we probe (0 = 200).
	MaxMetricProbes int
}

// Scan collects rules + ALERTS history into a Snapshot.
func Scan(ctx context.Context, opts ScanOptions) (*Snapshot, error) {
	if opts.Window <= 0 {
		opts.Window = 14 * 24 * time.Hour
	}
	client, err := prom.New(prom.Options{
		URL:    opts.URL,
		Auth:   opts.Auth,
		Gentle: opts.Gentle,
	})
	if err != nil {
		return nil, err
	}
	safeURL := client.BaseURL()

	end := time.Now().UTC()
	start := end.Add(-opts.Window)

	var notes, warnings []string

	groups, warn, err := fetchRules(ctx, client, opts)
	if err != nil {
		return nil, fmt.Errorf("fetch rules: %w", err)
	}
	warnings = append(warnings, warn...)
	if nAlerting(groups) == 0 {
		msg := "No alerting rules found in /api/v1/rules."
		if opts.RulesURL == "" {
			msg += " If you are scanning VictoriaMetrics (or another metrics-only store), pass --rules-url pointing at vmalert (or the ruler) that evaluates the alerts."
		} else {
			msg += fmt.Sprintf(" Checked rules at %s — confirm vmalert/ruler is reachable and has rule files loaded.", prom.RedactURL(opts.RulesURL))
		}
		warnings = append(warnings, msg)
		notes = append(notes, msg)
	}

	eval := prom.MinEvalInterval(groups)
	userStep := opts.Step > 0
	step := opts.Step
	if step <= 0 {
		step = prom.SuggestStep(opts.Window, eval)
	}
	if warn := StepCoarserWarning(userStep, step, eval); warn != "" {
		notes = append(notes, warn)
	} else if eval > 0 && step > eval {
		notes = append(notes, fmt.Sprintf(
			"Sampling step %s is coarser than rule evaluation interval %s — short flaps may be under-counted.",
			step, eval,
		))
	}
	if eval > 0 && step > time.Minute {
		notes = append(notes, fmt.Sprintf(
			"Sampling step %s exceeds 1m while evaluation is %s; capping fidelity may hide flapping.",
			step, eval,
		))
	}

	// Align window to step boundaries for stable sampling.
	start = prom.AlignTime(start, step)
	end = prom.AlignTime(end, step)
	if !end.After(start) {
		end = start.Add(step)
	}

	series, warn, err := client.QueryRange(ctx, `ALERTS`, start, end, step)
	if err != nil {
		return nil, fmt.Errorf("query ALERTS: %w", err)
	}
	warnings = append(warnings, warn...)

	// Cross-check with changes(ALERTS) / ALERTS_FOR_STATE when ALERTS looks empty but rules exist.
	if len(series) == 0 {
		if cross, w, err := client.QueryRange(ctx, `changes(ALERTS[5m]) > 0`, start, end, step); err == nil && len(cross) > 0 {
			notes = append(notes, "ALERTS matrix was empty but changes(ALERTS[5m]) returned series — history may use stale markers; interpret episode counts cautiously.")
			warnings = append(warnings, w...)
		}
		if state, w, err := client.QueryRange(ctx, `ALERTS_FOR_STATE`, start, end, step); err == nil && len(state) > 0 {
			notes = append(notes, "ALERTS_FOR_STATE has samples while ALERTS range was empty — pending/for-state tracking exists; firing reconstruction may be incomplete.")
			warnings = append(warnings, w...)
			// Use FOR_STATE as a weak signal by synthesizing zero-length markers? Better leave as note only.
			_ = state
		}
	}

	var availableStart time.Time
	for _, s := range series {
		for _, v := range s.Values {
			if availableStart.IsZero() || v.T.Before(availableStart) {
				availableStart = v.T
			}
		}
	}

	historyShort := false
	historyNote := ""
	if availableStart.IsZero() {
		historyNote = "No ALERTS samples found in the requested window (rules may not have fired, or history is empty)."
		historyShort = true
	} else {
		avail := end.Sub(availableStart)
		if avail < opts.Window-step*2 {
			historyShort = true
			historyNote = fmt.Sprintf(
				"Available ALERTS history (~%s since %s) is shorter than requested window (%s). Findings cover only available data.",
				roundDur(avail), availableStart.Format(time.RFC3339), roundDur(opts.Window),
			)
			notes = append(notes, historyNote)
		}
	}

	var missing []string
	if !opts.SkipMetricCheck {
		missing = findMissingMetrics(ctx, client, groups, opts.MaxMetricProbes)
	}

	buildInfo, _ := client.BuildInfo(ctx)
	flags, _ := client.Flags(ctx)

	snap := &Snapshot{
		SchemaVersion: SchemaVersion,
		ToolVersion:   version.String(),
		CreatedAt:     time.Now().UTC(),
		Source: SourceMeta{
			URL:       safeURL,
			BuildInfo: buildInfo,
			Flags:     flags,
		},
		Window: WindowMeta{
			Requested:      opts.Window,
			Start:          start,
			End:            end,
			Step:           step,
			AvailableStart: availableStart,
			HistoryShort:   historyShort,
			HistoryNote:    historyNote,
		},
		Rules:    groups,
		Series:   series,
		Missing:  missing,
		Notes:    dedupe(notes),
		Warnings: dedupe(warnings),
	}
	return snap, nil
}

func fetchRules(ctx context.Context, metricsClient *prom.Client, opts ScanOptions) ([]prom.RuleGroup, []string, error) {
	if opts.RulesURL == "" || opts.RulesURL == opts.URL {
		return metricsClient.Rules(ctx)
	}
	rulesClient, err := prom.New(prom.Options{
		URL:    opts.RulesURL,
		Auth:   opts.Auth,
		Gentle: opts.Gentle,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("rules-url: %w", err)
	}
	return rulesClient.Rules(ctx)
}

func nAlerting(groups []prom.RuleGroup) int {
	n := 0
	for _, g := range groups {
		for _, r := range g.Rules {
			if r.Type == "recording" {
				continue
			}
			if r.Name != "" {
				n++
			}
		}
	}
	return n
}

// StepCoarserWarning returns an explicit warning when a user-supplied --step
// is coarser than the rule evaluation interval.
func StepCoarserWarning(userStep bool, step, eval time.Duration) string {
	if !userStep || eval <= 0 || step <= eval {
		return ""
	}
	return fmt.Sprintf(
		"Warning: user-supplied --step %s is coarser than the rule evaluation interval %s. Short pending/firing periods between samples may be missed.",
		step, eval,
	)
}

func findMissingMetrics(ctx context.Context, client *prom.Client, groups []prom.RuleGroup, maxProbes int) []string {
	if maxProbes <= 0 {
		maxProbes = 200
	}
	seen := map[string]struct{}{}
	var candidates []string
	for _, g := range groups {
		for _, r := range g.Rules {
			if r.Type == "recording" {
				continue
			}
			names, err := prom.ExtractMetricSelectors(r.Query)
			if err != nil {
				continue
			}
			for _, name := range names {
				if isBuiltinMetric(name) {
					continue
				}
				if _, ok := seen[name]; ok {
					continue
				}
				seen[name] = struct{}{}
				candidates = append(candidates, name)
				if len(candidates) >= maxProbes {
					break
				}
			}
			if len(candidates) >= maxProbes {
				break
			}
		}
		if len(candidates) >= maxProbes {
			break
		}
	}
	sort.Strings(candidates)
	present, err := client.HasSeriesBatch(ctx, candidates, 40)
	if err != nil {
		cache := prom.NewSeriesCache()
		var missing []string
		for _, name := range candidates {
			ok, e := client.HasSeriesCached(ctx, cache, name)
			if e != nil || ok {
				continue
			}
			missing = append(missing, name)
		}
		return missing
	}
	var missing []string
	for _, name := range candidates {
		if !present[name] {
			missing = append(missing, name)
		}
	}
	return missing
}

func isBuiltinMetric(name string) bool {
	switch name {
	case "ALERTS", "ALERTS_FOR_STATE", "up", "scrape_duration_seconds", "scrape_samples_scraped":
		return true
	default:
		return false
	}
}

func roundDur(d time.Duration) string {
	if d >= 24*time.Hour {
		days := int(d.Hours() / 24)
		rem := d - time.Duration(days)*24*time.Hour
		if rem >= time.Hour {
			return fmt.Sprintf("%dd%dh", days, int(rem.Hours()))
		}
		return fmt.Sprintf("%dd", days)
	}
	if d >= time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return d.Truncate(time.Second).String()
}

func dedupe(in []string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
