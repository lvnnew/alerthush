package snapshot

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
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
	// SkipMetricCheck skips probing whether rule metrics exist.
	SkipMetricCheck bool
}

var metricNameRe = regexp.MustCompile(`([a-zA-Z_:][a-zA-Z0-9_:]*)`)

// Scan collects rules + ALERTS history into a Snapshot.
func Scan(ctx context.Context, opts ScanOptions) (*Snapshot, error) {
	if opts.Window <= 0 {
		opts.Window = 14 * 24 * time.Hour
	}
	step := opts.Step
	if step <= 0 {
		step = prom.SuggestStep(opts.Window)
	}
	client, err := prom.New(prom.Options{
		URL:    opts.URL,
		Auth:   opts.Auth,
		Gentle: opts.Gentle,
	})
	if err != nil {
		return nil, err
	}

	end := time.Now().UTC()
	start := end.Add(-opts.Window)

	var notes, warnings []string

	groups, warn, err := client.Rules(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch rules: %w", err)
	}
	warnings = append(warnings, warn...)

	series, warn, err := client.QueryRange(ctx, `ALERTS`, start, end, step)
	if err != nil {
		return nil, fmt.Errorf("query ALERTS: %w", err)
	}
	warnings = append(warnings, warn...)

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
		missing = findMissingMetrics(ctx, client, groups)
	}

	buildInfo, _ := client.BuildInfo(ctx)
	flags, _ := client.Flags(ctx)

	snap := &Snapshot{
		SchemaVersion: SchemaVersion,
		ToolVersion:   version.String(),
		CreatedAt:     time.Now().UTC(),
		Source: SourceMeta{
			URL:       opts.URL,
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
		Notes:    notes,
		Warnings: dedupe(warnings),
	}
	return snap, nil
}

func findMissingMetrics(ctx context.Context, client *prom.Client, groups []prom.RuleGroup) []string {
	seen := map[string]struct{}{}
	var missing []string
	for _, g := range groups {
		for _, r := range g.Rules {
			if r.Type == "recording" {
				continue
			}
			names := extractMetricNames(r.Query)
			for _, name := range names {
				if isBuiltinMetric(name) {
					continue
				}
				if _, ok := seen[name]; ok {
					continue
				}
				seen[name] = struct{}{}
				ok, err := client.HasSeries(ctx, name)
				if err != nil || ok {
					continue
				}
				missing = append(missing, name)
			}
		}
	}
	sort.Strings(missing)
	return missing
}

func extractMetricNames(query string) []string {
	// Strip strings and comments roughly, then pick identifier-like tokens that look like metrics.
	q := query
	// Remove quoted strings
	q = regexp.MustCompile(`"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'`).ReplaceAllString(q, " ")
	tokens := metricNameRe.FindAllString(q, -1)
	funcs := map[string]struct{}{
		"sum": {}, "min": {}, "max": {}, "avg": {}, "group": {}, "stddev": {}, "stdvar": {},
		"count": {}, "count_values": {}, "bottomk": {}, "topk": {}, "quantile": {},
		"abs": {}, "absent": {}, "absent_over_time": {}, "ceil": {}, "changes": {},
		"clamp": {}, "clamp_max": {}, "clamp_min": {}, "day_of_month": {}, "day_of_week": {},
		"days_in_month": {}, "delta": {}, "deriv": {}, "exp": {}, "floor": {},
		"histogram_quantile": {}, "holt_winters": {}, "hour": {}, "idelta": {}, "increase": {},
		"irate": {}, "label_join": {}, "label_replace": {}, "ln": {}, "log2": {}, "log10": {},
		"minute": {}, "month": {}, "predict_linear": {}, "rate": {}, "resets": {}, "round": {},
		"scalar": {}, "sgn": {}, "sort": {}, "sort_desc": {}, "sqrt": {}, "time": {},
		"timestamp": {}, "vector": {}, "year": {}, "avg_over_time": {}, "min_over_time": {},
		"max_over_time": {}, "sum_over_time": {}, "count_over_time": {}, "quantile_over_time": {},
		"stddev_over_time": {}, "stdvar_over_time": {}, "last_over_time": {}, "present_over_time": {},
		"acos": {}, "acosh": {}, "asin": {}, "asinh": {}, "atan": {}, "atanh": {}, "cos": {},
		"cosh": {}, "sin": {}, "sinh": {}, "tan": {}, "tanh": {}, "deg": {}, "rad": {}, "pi": {},
		"and": {}, "or": {}, "unless": {}, "on": {}, "ignoring": {}, "group_left": {}, "group_right": {},
		"offset": {}, "bool": {}, "by": {}, "without": {}, "atan2": {},
		"inf": {}, "nan": {},
	}
	seen := map[string]struct{}{}
	var out []string
	for _, t := range tokens {
		if _, ok := funcs[strings.ToLower(t)]; ok {
			continue
		}
		if strings.HasPrefix(t, "__") {
			continue
		}
		// Skip pure numbers already excluded by regex; skip label-like short tokens cautiously.
		if len(t) < 2 {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

func isBuiltinMetric(name string) bool {
	switch name {
	case "ALERTS", "ALERTS_FOR_STATE", "up", "scrape_duration_seconds", "scrape_samples_scraped":
		return true
	default:
		return strings.HasPrefix(name, "prometheus_") || strings.HasPrefix(name, "go_") || strings.HasPrefix(name, "process_")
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
