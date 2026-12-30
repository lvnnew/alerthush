package analyze

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/lvnnew/alerthush/internal/config"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

// Severity levels (ordered).
type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
	SeverityInfo     Severity = "info"
)

// SeverityRank for comparisons.
func SeverityRank(s Severity) int {
	switch s {
	case SeverityCritical:
		return 5
	case SeverityHigh:
		return 4
	case SeverityMedium:
		return 3
	case SeverityLow:
		return 2
	case SeverityInfo:
		return 1
	default:
		return 0
	}
}

// ParseSeverity parses a severity string.
func ParseSeverity(s string) (Severity, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical":
		return SeverityCritical, nil
	case "high":
		return SeverityHigh, nil
	case "medium":
		return SeverityMedium, nil
	case "low":
		return SeverityLow, nil
	case "info":
		return SeverityInfo, nil
	case "":
		return "", fmt.Errorf("empty severity")
	default:
		return "", fmt.Errorf("unknown severity %q", s)
	}
}

// Kind classifies a finding.
type Kind string

const (
	KindFlapping        Kind = "flapping"
	KindAlwaysFiring    Kind = "always_firing"
	KindShortLived      Kind = "short_lived"
	KindNoisy           Kind = "noisy"
	KindHighCardinality Kind = "high_cardinality"
	KindCoFiring        Kind = "co_firing"
	KindNeverFired      Kind = "never_fired"
	KindMissingMetric   Kind = "missing_metric"
	KindBrokenRule      Kind = "broken_rule"
	KindMissingFor      Kind = "missing_for"
	KindMissingSeverity Kind = "missing_severity"
	KindMissingRunbook  Kind = "missing_runbook"
)

// Finding is one evidence-backed issue or hygiene note.
type Finding struct {
	ID             string            `json:"id"`
	Kind           Kind              `json:"kind"`
	Severity       Severity          `json:"severity"`
	AlertName      string            `json:"alert_name,omitempty"`
	Title          string            `json:"title"`
	Evidence       string            `json:"evidence"`
	Fix            string            `json:"fix"`
	Recommendation *Recommendation   `json:"recommendation,omitempty"`
	Labels         map[string]string `json:"labels,omitempty"`
}

// Result is the full analysis output.
type Result struct {
	Stats      []AlertStats        `json:"stats"`
	Findings   []Finding           `json:"findings"`
	TotalEps   int                 `json:"total_episodes"`
	Window     snapshot.WindowMeta `json:"window"`
	Notes      []string            `json:"notes,omitempty"`
	ApproxNote string              `json:"approximation_note"`
}

// Analyze runs detectors and recommendations on a snapshot.
func Analyze(snap *snapshot.Snapshot, cfg *config.Config) *Result {
	if cfg == nil {
		cfg, _ = config.Load("")
	}
	stats := BuildStats(snap)
	var filtered []AlertStats
	for _, s := range stats {
		if cfg.ShouldIgnoreAlert(s.AlertName) {
			continue
		}
		if s.Group != "" && cfg.ShouldIgnoreGroup(s.Group) {
			continue
		}
		filtered = append(filtered, s)
	}
	stats = filtered

	totalEps := 0
	for _, s := range stats {
		totalEps += len(s.Episodes)
	}

	var findings []Finding
	findings = append(findings, detectFlapping(stats, cfg)...)
	findings = append(findings, detectAlwaysFiring(stats, cfg)...)
	findings = append(findings, detectShortLived(stats, cfg)...)
	findings = append(findings, detectNoisy(stats, cfg, totalEps)...)
	findings = append(findings, detectHighCardinality(stats, cfg)...)
	findings = append(findings, detectCoFiring(stats, cfg)...)
	findings = append(findings, detectNeverFired(stats)...)
	findings = append(findings, detectBrokenRules(snap, cfg)...)
	findings = append(findings, detectMissingFor(stats, cfg)...)
	findings = append(findings, detectMissingAnnotations(stats, cfg)...)
	findings = append(findings, detectMissingMetrics(snap, cfg)...)

	// Attach recommendations for flapping / short-lived.
	for i := range findings {
		f := &findings[i]
		if f.AlertName == "" {
			continue
		}
		st := findStats(stats, f.AlertName)
		if st == nil {
			continue
		}
		switch f.Kind {
		case KindFlapping, KindShortLived, KindNoisy:
			if rec := SuggestFor(*st, cfg); rec != nil {
				f.Recommendation = rec
				if f.Fix == "" {
					f.Fix = rec.Summary
				}
			}
		case KindAlwaysFiring:
			f.Recommendation = &Recommendation{
				Summary: "Tune the expression or raise thresholds so the alert is not perpetually true; always-on alerts train responders to ignore pages.",
				Honest:  "Share of window is estimated from sampled ALERTS series.",
			}
		}
	}

	applySeverityOverrides(findings, cfg)

	sort.SliceStable(findings, func(i, j int) bool {
		ri, rj := SeverityRank(findings[i].Severity), SeverityRank(findings[j].Severity)
		if ri != rj {
			return ri > rj
		}
		return findings[i].AlertName < findings[j].AlertName
	})

	notes := append([]string{}, snap.Notes...)
	if snap.Window.HistoryShort && snap.Window.HistoryNote != "" {
		already := false
		for _, n := range notes {
			if n == snap.Window.HistoryNote {
				already = true
				break
			}
		}
		if !already {
			notes = append(notes, snap.Window.HistoryNote)
		}
	}

	return &Result{
		Stats:      stats,
		Findings:   findings,
		TotalEps:   totalEps,
		Window:     snap.Window,
		Notes:      notes,
		ApproxNote: "Episode counts and durations are reconstructed from sampled ALERTS range queries; short blips between scrape steps may be missed or merged. Suggested `for` / `keep_firing_for` backtests are approximations.",
	}
}

func findStats(stats []AlertStats, name string) *AlertStats {
	for i := range stats {
		if stats[i].AlertName == name {
			return &stats[i]
		}
	}
	return nil
}

func detectFlapping(stats []AlertStats, cfg *config.Config) []Finding {
	var out []Finding
	th := cfg.Thresholds
	for _, s := range stats {
		if len(s.Episodes) < th.FlapMinEpisodes {
			continue
		}
		if s.MedianDuration == 0 || s.MedianDuration > th.FlapMaxMedian {
			continue
		}
		out = append(out, Finding{
			ID:        fmt.Sprintf("flapping:%s", s.AlertName),
			Kind:      KindFlapping,
			Severity:  SeverityHigh,
			AlertName: s.AlertName,
			Title:     "Flapping alert",
			Evidence: fmt.Sprintf(
				"%d firing episodes in window; median duration %s (threshold ≤ %s, ≥ %d episodes)",
				len(s.Episodes), dur(s.MedianDuration), dur(th.FlapMaxMedian), th.FlapMinEpisodes,
			),
			Fix: "Increase `for:` (and optionally `keep_firing_for:`) so brief recoveries do not reset the alert.",
		})
	}
	return out
}

func detectAlwaysFiring(stats []AlertStats, cfg *config.Config) []Finding {
	var out []Finding
	th := cfg.Thresholds
	for _, s := range stats {
		if s.ShareFiring < th.AlwaysFiringShare {
			continue
		}
		if len(s.Episodes) == 0 {
			continue
		}
		// Dense overlapping flaps that cover the window are "noisy", not a single stuck alert.
		merged := mergeEpisodes(s.Episodes)
		if len(merged) > 5 && s.MedianDuration < time.Hour {
			continue
		}
		out = append(out, Finding{
			ID:        fmt.Sprintf("always_firing:%s", s.AlertName),
			Kind:      KindAlwaysFiring,
			Severity:  SeverityCritical,
			AlertName: s.AlertName,
			Title:     "Always firing",
			Evidence: fmt.Sprintf(
				"Firing %.0f%% of the analysis window (%s covered; %d raw episodes / %d merged)",
				s.ShareFiring*100, dur(s.TotalFiring), len(s.Episodes), len(merged),
			),
			Fix: "Fix the underlying condition or adjust the threshold/expression; perpetual alerts create alert fatigue.",
		})
	}
	return out
}

func detectShortLived(stats []AlertStats, cfg *config.Config) []Finding {
	var out []Finding
	th := cfg.Thresholds
	for _, s := range stats {
		if len(s.Episodes) < th.ShortLivedMinEps {
			continue
		}
		if s.MedianDuration == 0 || s.MedianDuration > th.ShortLivedMedian {
			continue
		}
		// Avoid duplicate with flapping when both match — still emit short_lived if not flapping-level count.
		out = append(out, Finding{
			ID:        fmt.Sprintf("short_lived:%s", s.AlertName),
			Kind:      KindShortLived,
			Severity:  SeverityMedium,
			AlertName: s.AlertName,
			Title:     "Short-lived alert",
			Evidence: fmt.Sprintf(
				"%d episodes with median duration %s (≤ %s)",
				len(s.Episodes), dur(s.MedianDuration), dur(th.ShortLivedMedian),
			),
			Fix: "Add or increase `for:` to suppress transient spikes.",
		})
	}
	return out
}

func detectNoisy(stats []AlertStats, cfg *config.Config, totalEps int) []Finding {
	if totalEps == 0 {
		return nil
	}
	var out []Finding
	th := cfg.Thresholds
	for _, s := range stats {
		share := float64(len(s.Episodes)) / float64(totalEps)
		if share < th.NoisyEpisodeShare {
			continue
		}
		out = append(out, Finding{
			ID:        fmt.Sprintf("noisy:%s", s.AlertName),
			Kind:      KindNoisy,
			Severity:  SeverityHigh,
			AlertName: s.AlertName,
			Title:     "Noisy alert (dominates volume)",
			Evidence: fmt.Sprintf(
				"%d / %d episodes (%.0f%% of all firing episodes in the window)",
				len(s.Episodes), totalEps, share*100,
			),
			Fix: "Tighten the expression, raise `for:`, or split noisy label sets into a separate lower-severity route.",
		})
	}
	return out
}

func detectHighCardinality(stats []AlertStats, cfg *config.Config) []Finding {
	var out []Finding
	th := cfg.Thresholds
	for _, s := range stats {
		if s.DistinctSets < th.HighCardinalityMin {
			continue
		}
		top := ""
		if len(s.LabelSets) > 0 {
			top = FormatLabels(s.LabelSets[0].Labels)
		}
		out = append(out, Finding{
			ID:        fmt.Sprintf("high_cardinality:%s", s.AlertName),
			Kind:      KindHighCardinality,
			Severity:  SeverityMedium,
			AlertName: s.AlertName,
			Title:     "High cardinality alert",
			Evidence: fmt.Sprintf(
				"%d distinct label sets; top offender %s with %d episodes",
				s.DistinctSets, top, len(s.LabelSets[0].Episodes),
			),
			Fix: "Reduce labels on the alert, aggregate in the expression, or inhibit low-value series.",
		})
	}
	return out
}

func detectCoFiring(stats []AlertStats, cfg *config.Config) []Finding {
	th := cfg.Thresholds
	type pair struct{ a, b string }
	seen := map[pair]struct{}{}
	var out []Finding
	for i := 0; i < len(stats); i++ {
		for j := i + 1; j < len(stats); j++ {
			a, b := stats[i], stats[j]
			if len(a.Episodes) < 3 || len(b.Episodes) < 3 {
				continue
			}
			ov := timelineOverlap(a, b)
			if ov < th.CoFireMinOverlap {
				continue
			}
			p := pair{a.AlertName, b.AlertName}
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			out = append(out, Finding{
				ID:        fmt.Sprintf("co_firing:%s:%s", a.AlertName, b.AlertName),
				Kind:      KindCoFiring,
				Severity:  SeverityLow,
				AlertName: a.AlertName,
				Title:     "Co-firing duplicate pair",
				Evidence: fmt.Sprintf(
					"%s and %s overlap ≈ %.0f%% of combined firing time (threshold ≥ %.0f%%)",
					a.AlertName, b.AlertName, ov*100, th.CoFireMinOverlap*100,
				),
				Fix: "Add an inhibit rule, or merge into one alert with clearer routing labels.",
				Labels: map[string]string{
					"other": b.AlertName,
				},
			})
		}
	}
	return out
}

func timelineOverlap(a, b AlertStats) float64 {
	// Approximate Jaccard on hourly buckets of firing seconds.
	var inter, uni float64
	for h := 0; h < 24; h++ {
		x, y := a.HourlyHistogram[h], b.HourlyHistogram[h]
		inter += min(x, y)
		uni += max(x, y)
	}
	if uni == 0 {
		return 0
	}
	return inter / uni
}

func detectNeverFired(stats []AlertStats) []Finding {
	var out []Finding
	for _, s := range stats {
		if len(s.Episodes) > 0 {
			continue
		}
		if s.Rule == nil {
			continue
		}
		out = append(out, Finding{
			ID:        fmt.Sprintf("never_fired:%s", s.AlertName),
			Kind:      KindNeverFired,
			Severity:  SeverityInfo,
			AlertName: s.AlertName,
			Title:     "Never fired in window",
			Evidence:  "No ALERTS firing samples for this rule in the analysis window. Rare critical alerts can be legitimate — informational only.",
			Fix:       "Confirm the expression still matches production metrics; keep if intentionally rare.",
		})
	}
	return out
}

func detectBrokenRules(snap *snapshot.Snapshot, cfg *config.Config) []Finding {
	var out []Finding
	for _, g := range snap.Rules {
		if cfg.ShouldIgnoreGroup(g.Name) {
			continue
		}
		for _, r := range g.Rules {
			if r.Type == "recording" {
				continue
			}
			if cfg.ShouldIgnoreAlert(r.Name) {
				continue
			}
			if r.Health == "err" || r.LastError != "" {
				out = append(out, Finding{
					ID:        fmt.Sprintf("broken_rule:%s", r.Name),
					Kind:      KindBrokenRule,
					Severity:  SeverityCritical,
					AlertName: r.Name,
					Title:     "Broken / erroring rule",
					Evidence:  fmt.Sprintf("health=%s lastError=%s", r.Health, r.LastError),
					Fix:       "Fix the PromQL or dependent metrics; an erroring rule will not page when it should.",
				})
			}
		}
	}
	return out
}

func detectMissingFor(stats []AlertStats, cfg *config.Config) []Finding {
	var out []Finding
	for _, s := range stats {
		if s.Rule == nil {
			continue
		}
		if s.Rule.Duration > 0 {
			continue
		}
		// Only flag if there is evidence of short flaps or any firing.
		if len(s.Episodes) == 0 {
			continue
		}
		out = append(out, Finding{
			ID:        fmt.Sprintf("missing_for:%s", s.AlertName),
			Kind:      KindMissingFor,
			Severity:  SeverityLow,
			AlertName: s.AlertName,
			Title:     "Missing for: duration",
			Evidence:  fmt.Sprintf("Rule has no `for:`; observed %d episodes (median %s)", len(s.Episodes), dur(s.MedianDuration)),
			Fix:       "Set `for:` to require sustained breach before firing.",
		})
	}
	return out
}

func detectMissingAnnotations(stats []AlertStats, cfg *config.Config) []Finding {
	var out []Finding
	for _, s := range stats {
		if s.Rule == nil {
			continue
		}
		sev := ""
		if s.Rule.Labels != nil {
			sev = s.Rule.Labels["severity"]
		}
		if sev == "" {
			out = append(out, Finding{
				ID:        fmt.Sprintf("missing_severity:%s", s.AlertName),
				Kind:      KindMissingSeverity,
				Severity:  SeverityInfo,
				AlertName: s.AlertName,
				Title:     "Missing severity label",
				Evidence:  "No labels.severity on the alerting rule.",
				Fix:       "Add labels.severity (e.g. critical|warning|info) for routing.",
			})
		}
		runbook := ""
		if s.Rule.Annotations != nil {
			runbook = firstNonEmpty(s.Rule.Annotations["runbook_url"], s.Rule.Annotations["runbook"])
		}
		if runbook == "" {
			out = append(out, Finding{
				ID:        fmt.Sprintf("missing_runbook:%s", s.AlertName),
				Kind:      KindMissingRunbook,
				Severity:  SeverityInfo,
				AlertName: s.AlertName,
				Title:     "Missing runbook annotation",
				Evidence:  "No annotations.runbook_url (or runbook) on the alerting rule.",
				Fix:       "Add annotations.runbook_url pointing to operator docs.",
			})
		}
	}
	return out
}

func detectMissingMetrics(snap *snapshot.Snapshot, cfg *config.Config) []Finding {
	var out []Finding
	for _, m := range snap.Missing {
		out = append(out, Finding{
			ID:       fmt.Sprintf("missing_metric:%s", m),
			Kind:     KindMissingMetric,
			Severity: SeverityHigh,
			Title:    "Rule references missing metric",
			Evidence: fmt.Sprintf("Metric %q had no series near scan time (rules may never fire).", m),
			Fix:      "Fix the metric name, enable the exporter, or remove dead rules.",
			Labels:   map[string]string{"metric": m},
		})
	}
	return out
}

func applySeverityOverrides(findings []Finding, cfg *config.Config) {
	if cfg == nil || len(cfg.SeverityOverrides) == 0 {
		return
	}
	for i := range findings {
		if v, ok := cfg.SeverityOverrides[findings[i].ID]; ok {
			if sev, err := ParseSeverity(v); err == nil {
				findings[i].Severity = sev
			}
		}
		if v, ok := cfg.SeverityOverrides[string(findings[i].Kind)]; ok {
			if sev, err := ParseSeverity(v); err == nil {
				findings[i].Severity = sev
			}
		}
	}
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func dur(d time.Duration) string {
	if d < time.Second {
		return d.String()
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		m := int(d.Minutes())
		s := int(d.Seconds()) % 60
		if s == 0 {
			return fmt.Sprintf("%dm", m)
		}
		return fmt.Sprintf("%dm%ds", m, s)
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%dm", h, m)
}

// TopOffenders returns up to n label sets by episode count for an alert.
func TopOffenders(s AlertStats, n int) []LabelSetStats {
	if n <= 0 || n > len(s.LabelSets) {
		n = len(s.LabelSets)
	}
	return s.LabelSets[:n]
}

// FailOn reports whether any finding meets the minimum severity for CI gating.
func FailOn(findings []Finding, min Severity) bool {
	rank := SeverityRank(min)
	for _, f := range findings {
		if SeverityRank(f.Severity) >= rank {
			return true
		}
	}
	return false
}
