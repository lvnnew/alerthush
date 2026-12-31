package analyze

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/lvnnew/alerthush/internal/config"
	"github.com/lvnnew/alerthush/internal/prom"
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
	KindFrequent        Kind = "frequent"
	KindNoisy           Kind = "noisy"
	KindHighCardinality Kind = "high_cardinality"
	KindCoFiring        Kind = "co_firing"
	KindNeverFired      Kind = "never_fired"
	KindMissingMetric   Kind = "missing_metric"
	KindBrokenRule      Kind = "broken_rule"
	KindMissingFor      Kind = "missing_for"
	KindMissingSeverity Kind = "missing_severity"
	KindMissingRunbook  Kind = "missing_runbook"
	KindAmbiguous       Kind = "ambiguous_name"
)

// KindTitle is a human-readable finding name.
func KindTitle(k Kind) string {
	switch k {
	case KindFlapping:
		return "Flapping"
	case KindAlwaysFiring:
		return "Always firing"
	case KindShortLived:
		return "Short-lived"
	case KindFrequent:
		return "Frequent"
	case KindNoisy:
		return "Noisy"
	case KindHighCardinality:
		return "High cardinality"
	case KindCoFiring:
		return "Co-firing pair"
	case KindNeverFired:
		return "Never fired"
	case KindMissingMetric:
		return "Missing metric"
	case KindBrokenRule:
		return "Broken rule"
	case KindMissingFor:
		return "Missing for"
	case KindMissingSeverity:
		return "Missing severity"
	case KindMissingRunbook:
		return "Missing runbook"
	case KindAmbiguous:
		return "Ambiguous alert name"
	default:
		return string(k)
	}
}

// Finding is one evidence-backed issue or hygiene note.
type Finding struct {
	ID             string            `json:"id"`
	Kind           Kind              `json:"kind"`
	Severity       Severity          `json:"severity"`
	AlertName      string            `json:"alert_name,omitempty"`
	Group          string            `json:"group,omitempty"`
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
	findings = append(findings, detectAmbiguous(stats)...)
	findings = append(findings, detectFlappingAndFrequent(stats, cfg)...)
	findings = append(findings, detectAlwaysFiring(stats, cfg)...)
	findings = append(findings, detectNoisy(stats, cfg, totalEps)...)
	findings = append(findings, detectHighCardinality(stats, cfg)...)
	findings = append(findings, detectCoFiring(stats, cfg)...)
	findings = append(findings, detectNeverFired(stats)...)
	findings = append(findings, detectBrokenRules(snap, cfg)...)
	findings = append(findings, detectMissingFor(stats, cfg)...)
	findings = append(findings, detectMissingAnnotations(stats, cfg)...)
	findings = append(findings, detectMissingMetrics(snap, cfg)...)

	findings = dedupeStackedFindings(findings)

	keepAlerts := map[string]bool{}
	for i := range findings {
		f := &findings[i]
		if f.AlertName == "" || f.Kind == KindAmbiguous {
			continue
		}
		st := findStats(stats, f.AlertName, f.Group)
		if st == nil || st.Ambiguous {
			continue
		}
		switch f.Kind {
		case KindFlapping, KindShortLived, KindFrequent, KindNoisy:
			if rec := SuggestFor(*st, cfg); rec != nil {
				f.Recommendation = rec
				if f.Fix == "" || strings.HasPrefix(f.Fix, "Increase") || strings.HasPrefix(f.Fix, "Add") || strings.HasPrefix(f.Fix, "Tighten") {
					if rec.Headline != "" {
						f.Fix = rec.Headline
					} else {
						f.Fix = rec.Summary
					}
				}
				if rec.SuggestedKeep > 0 && rec.SuggestedFor == 0 {
					keepAlerts[f.AlertName+"\t"+f.Group] = true
				}
			}
		case KindAlwaysFiring:
			f.Recommendation = &Recommendation{
				Summary: "Tune the expression or raise thresholds so the alert is not perpetually true; always-on alerts train responders to ignore pages.",
				Honest:  "Share of window is estimated from sampled ALERTS series.",
			}
		}
	}
	// Drop conflicting "Set for" hints when the chosen recommendation is keep_firing_for.
	for i := range findings {
		f := &findings[i]
		if f.Kind != KindMissingFor {
			continue
		}
		if !keepAlerts[f.AlertName+"\t"+f.Group] {
			continue
		}
		f.Fix = "A keep_firing_for recommendation already targets short recoveries for this alert; review that before adding `for:`."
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
		ApproxNote: "Episode counts and durations are reconstructed from sampled ALERTS range queries; short blips between scrape steps may be missed or merged. Suggested `for` / `keep_firing_for` backtests are approximations based on condition duration (pending+firing).",
	}
}

func findStats(stats []AlertStats, name, group string) *AlertStats {
	for i := range stats {
		if !strings.EqualFold(stats[i].AlertName, name) {
			continue
		}
		if group == "" || stats[i].Group == group {
			return &stats[i]
		}
	}
	for i := range stats {
		if strings.EqualFold(stats[i].AlertName, name) {
			return &stats[i]
		}
	}
	return nil
}

func detectAmbiguous(stats []AlertStats) []Finding {
	var out []Finding
	for _, s := range stats {
		if !s.Ambiguous {
			continue
		}
		out = append(out, Finding{
			ID:        fmt.Sprintf("ambiguous:%s", s.AlertName),
			Kind:      KindAmbiguous,
			Severity:  SeverityInfo,
			AlertName: s.AlertName,
			Title:     KindTitle(KindAmbiguous),
			Evidence:  fmt.Sprintf("Alert name appears in groups %s; series could not be attributed uniquely — recommendations skipped", strings.Join(s.Groups, ", ")),
			Fix:       "Rename rules or add distinguishing labels so each group is unique.",
		})
	}
	return out
}

// detectFlappingAndFrequent: flapping requires short gaps; otherwise short-lived or frequent.
func detectFlappingAndFrequent(stats []AlertStats, cfg *config.Config) []Finding {
	var out []Finding
	th := cfg.Thresholds
	flapGapMax := th.FlapMaxGap
	if flapGapMax == 0 {
		flapGapMax = 30 * time.Minute
	}
	for _, s := range stats {
		if len(s.Episodes) < th.FlapMinEpisodes {
			// Still check short_lived with lower count threshold.
			if len(s.Episodes) >= th.ShortLivedMinEps && s.MedianDuration > 0 && s.MedianDuration <= th.ShortLivedMedian {
				out = append(out, Finding{
					ID:        findingID("short_lived", s),
					Kind:      KindShortLived,
					Severity:  SeverityMedium,
					AlertName: s.AlertName,
					Group:     s.Group,
					Title:     KindTitle(KindShortLived),
					Evidence: fmt.Sprintf(
						"%d %s with median duration %s (≤ %s)",
						len(s.Episodes), Plural(len(s.Episodes), "episode", "episodes"),
						HumanDuration(s.MedianDuration), HumanDuration(th.ShortLivedMedian),
					),
					Fix: "Add or increase `for:` to suppress transient spikes.",
				})
			}
			continue
		}
		shortMedian := s.MedianDuration > 0 && s.MedianDuration <= th.FlapMaxMedian
		// MedianGap is the median of per-label-set recovery gaps (not interleaved series).
		shortGaps := s.MedianGap > 0 && s.MedianGap <= flapGapMax
		if shortMedian && shortGaps {
			out = append(out, Finding{
				ID:        findingID("flapping", s),
				Kind:      KindFlapping,
				Severity:  SeverityHigh,
				AlertName: s.AlertName,
				Group:     s.Group,
				Title:     KindTitle(KindFlapping),
				Evidence: fmt.Sprintf(
					"%d %s; median duration %s; median gap within a series %s (flapping needs short gaps ≤ %s)",
					len(s.Episodes), Plural(len(s.Episodes), "episode", "episodes"),
					HumanDuration(s.MedianDuration), HumanDuration(s.MedianGap), HumanDuration(flapGapMax),
				),
				Fix: "Increase `for:` (and optionally `keep_firing_for:`) so brief recoveries do not reset the alert.",
			})
			continue
		}
		if shortMedian {
			out = append(out, Finding{
				ID:        findingID("short_lived", s),
				Kind:      KindShortLived,
				Severity:  SeverityMedium,
				AlertName: s.AlertName,
				Group:     s.Group,
				Title:     KindTitle(KindShortLived),
				Evidence: fmt.Sprintf(
					"%d %s with median duration %s; gaps are not short (median gap %s) — frequent, not flapping",
					len(s.Episodes), Plural(len(s.Episodes), "episode", "episodes"),
					HumanDuration(s.MedianDuration), HumanDuration(s.MedianGap),
				),
				Fix: "Add or increase `for:` to suppress transient spikes.",
			})
			continue
		}
		// Many episodes but not short — frequent at lower severity.
		if len(s.Episodes) >= th.FlapMinEpisodes*2 {
			out = append(out, Finding{
				ID:        findingID("frequent", s),
				Kind:      KindFrequent,
				Severity:  SeverityLow,
				AlertName: s.AlertName,
				Group:     s.Group,
				Title:     KindTitle(KindFrequent),
				Evidence: fmt.Sprintf(
					"%d %s over the window (median duration %s, median gap %s)",
					len(s.Episodes), Plural(len(s.Episodes), "episode", "episodes"),
					HumanDuration(s.MedianDuration), HumanDuration(s.MedianGap),
				),
				Fix: "Review routing/inhibition or raise thresholds if the volume is noise.",
			})
		}
	}
	return out
}

func detectAlwaysFiring(stats []AlertStats, cfg *config.Config) []Finding {
	var out []Finding
	th := cfg.Thresholds
	for _, s := range stats {
		if len(s.Episodes) == 0 {
			continue
		}
		window := s.WindowEnd.Sub(s.WindowStart)
		if window <= 0 {
			continue
		}
		// Evaluate per label set so staggered multi-series flaps are not
		// mistaken for one perpetual alert (aggregate share can look high).
		if len(s.LabelSets) > 0 {
			alwaysSets := 0
			for _, ls := range s.LabelSets {
				if labelSetAlwaysFiring(ls, window, th.AlwaysFiringShare) {
					alwaysSets++
				}
			}
			// Require a majority of series to be individually always-firing.
			if alwaysSets == 0 || alwaysSets*2 < len(s.LabelSets) {
				continue
			}
		} else if s.ShareFiring < th.AlwaysFiringShare {
			continue
		}
		merged := mergeEpisodes(s.Episodes)
		if len(merged) > 5 && s.MedianDuration < time.Hour {
			continue
		}
		out = append(out, Finding{
			ID:        findingID("always_firing", s),
			Kind:      KindAlwaysFiring,
			Severity:  SeverityCritical,
			AlertName: s.AlertName,
			Group:     s.Group,
			Title:     KindTitle(KindAlwaysFiring),
			Evidence: fmt.Sprintf(
				"Firing %.0f%% of the analysis window (%s covered; %d raw %s / %d merged)",
				s.ShareFiring*100, HumanDuration(s.TotalFiring),
				len(s.Episodes), Plural(len(s.Episodes), "episode", "episodes"), len(merged),
			),
			Fix: "Fix the underlying condition or adjust the threshold/expression; perpetual alerts create alert fatigue.",
		})
	}
	return out
}

func labelSetAlwaysFiring(ls LabelSetStats, window time.Duration, shareTh float64) bool {
	if window <= 0 || len(ls.Episodes) == 0 {
		return false
	}
	merged := mergeEpisodes(ls.Episodes)
	var total time.Duration
	for _, e := range merged {
		total += e.Duration()
	}
	share := float64(total) / float64(window)
	if share > 1 {
		share = 1
	}
	if share < shareTh {
		return false
	}
	// Many short merged episodes → flapping duty cycle, not always-on.
	if len(merged) > 5 {
		med := percentileDuration(durationsOf(ls.Episodes), 0.5)
		if med > 0 && med < time.Hour {
			return false
		}
	}
	return true
}

func durationsOf(eps []Episode) []time.Duration {
	out := make([]time.Duration, 0, len(eps))
	for _, e := range eps {
		out = append(out, e.Duration())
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
			ID:        findingID("noisy", s),
			Kind:      KindNoisy,
			Severity:  SeverityHigh,
			AlertName: s.AlertName,
			Group:     s.Group,
			Title:     KindTitle(KindNoisy),
			Evidence: fmt.Sprintf(
				"%d / %d %s (%.0f%% of all firing episodes in the window)",
				len(s.Episodes), totalEps, Plural(totalEps, "episode", "episodes"), share*100,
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
		nTop := 0
		if len(s.LabelSets) > 0 {
			top = FormatLabels(s.LabelSets[0].Labels)
			nTop = len(s.LabelSets[0].Episodes)
		}
		out = append(out, Finding{
			ID:        findingID("high_cardinality", s),
			Kind:      KindHighCardinality,
			Severity:  SeverityMedium,
			AlertName: s.AlertName,
			Group:     s.Group,
			Title:     KindTitle(KindHighCardinality),
			Evidence: fmt.Sprintf(
				"%d distinct label sets; top offender %s with %d %s",
				s.DistinctSets, top, nTop, Plural(nTop, "episode", "episodes"),
			),
			Fix: "Reduce labels on the alert, aggregate in the expression, or inhibit low-value series.",
		})
	}
	return out
}

func detectCoFiring(stats []AlertStats, cfg *config.Config) []Finding {
	th := cfg.Thresholds
	minOverlap := th.CoFireMinOverlap
	if minOverlap <= 0 {
		minOverlap = 0.85
	}
	const maxClusters = 50
	const minCoOccur = 3

	n := len(stats)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		if parent[x] != x {
			parent[x] = find(parent[x])
		}
		return parent[x]
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[rb] = ra
		}
	}

	type edge struct {
		i, j int
		ov   float64
		co   int
	}
	var edges []edge
	checked := 0
	for i := 0; i < n; i++ {
		if len(stats[i].Episodes) < minCoOccur {
			continue
		}
		for j := i + 1; j < n; j++ {
			if len(stats[j].Episodes) < minCoOccur {
				continue
			}
			checked++
			if checked > maxClusters*40 {
				break
			}
			ov, co := timelineOverlapRatio(stats[i].Episodes, stats[j].Episodes)
			if co < minCoOccur || ov < minOverlap {
				continue
			}
			edges = append(edges, edge{i: i, j: j, ov: ov, co: co})
			union(i, j)
		}
	}
	if len(edges) == 0 {
		return nil
	}

	clusters := map[int][]int{}
	for i := 0; i < n; i++ {
		if len(stats[i].Episodes) < minCoOccur {
			continue
		}
		// Only include nodes that participated in at least one edge.
		inEdge := false
		for _, e := range edges {
			if e.i == i || e.j == i {
				inEdge = true
				break
			}
		}
		if !inEdge {
			continue
		}
		r := find(i)
		clusters[r] = append(clusters[r], i)
	}

	var roots []int
	for r, members := range clusters {
		if len(members) < 2 {
			continue
		}
		roots = append(roots, r)
	}
	sort.Ints(roots)

	var out []Finding
	for _, r := range roots {
		if len(out) >= maxClusters {
			break
		}
		members := clusters[r]
		sort.Slice(members, func(a, b int) bool {
			return stats[members[a]].AlertName < stats[members[b]].AlertName
		})
		names := make([]string, 0, len(members))
		for _, idx := range members {
			names = append(names, stats[idx].AlertName)
		}
		// Best edge inside the cluster for evidence numbers.
		bestOV, bestCO := 0.0, 0
		for _, e := range edges {
			if find(e.i) != r {
				continue
			}
			if e.ov > bestOV || (e.ov == bestOV && e.co > bestCO) {
				bestOV, bestCO = e.ov, e.co
			}
		}
		primary := stats[members[0]]
		others := strings.Join(names[1:], ", ")
		evidence := fmt.Sprintf(
			"Cluster of %d related alerts (%s); strongest pair overlap ≈ %.0f%% (%d co-occurrences)",
			len(names), strings.Join(names, ", "), bestOV*100, bestCO,
		)
		out = append(out, Finding{
			ID:        fmt.Sprintf("co_firing:%s", strings.Join(names, "+")),
			Kind:      KindCoFiring,
			Severity:  SeverityLow,
			AlertName: primary.AlertName,
			Group:     primary.Group,
			Title:     KindTitle(KindCoFiring),
			Evidence:  evidence,
			Fix:       "Add inhibit rules within the cluster, or merge related alerts with clearer routing labels.",
			Labels: map[string]string{
				"cluster": strings.Join(names, ","),
				"other":   others,
			},
		})
	}
	return out
}

// timelineOverlapRatio computes Jaccard overlap of firing intervals and counts co-occurrences.
func timelineOverlapRatio(a, b []Episode) (overlap float64, coOccurrences int) {
	ma := mergeEpisodes(a)
	mb := mergeEpisodes(b)
	var inter, uni time.Duration
	i, j := 0, 0
	for i < len(ma) && j < len(mb) {
		lo := ma[i].Start
		if mb[j].Start.After(lo) {
			lo = mb[j].Start
		}
		hi := ma[i].End
		if mb[j].End.Before(hi) {
			hi = mb[j].End
		}
		if hi.After(lo) {
			inter += hi.Sub(lo)
			coOccurrences++
		}
		if ma[i].End.Before(mb[j].End) {
			i++
		} else {
			j++
		}
	}
	for _, e := range ma {
		uni += e.Duration()
	}
	for _, e := range mb {
		uni += e.Duration()
	}
	uni -= inter // Jaccard: |A∪B| = |A|+|B|-|A∩B|
	if uni <= 0 {
		return 0, coOccurrences
	}
	return float64(inter) / float64(uni), coOccurrences
}

func detectNeverFired(stats []AlertStats) []Finding {
	var out []Finding
	for _, s := range stats {
		if len(s.Episodes) > 0 || s.Rule == nil {
			continue
		}
		out = append(out, Finding{
			ID:        findingID("never_fired", s),
			Kind:      KindNeverFired,
			Severity:  SeverityInfo,
			AlertName: s.AlertName,
			Group:     s.Group,
			Title:     KindTitle(KindNeverFired),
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
			if r.Type == "recording" || cfg.ShouldIgnoreAlert(r.Name) {
				continue
			}
			if r.Health == "err" || r.LastError != "" {
				out = append(out, Finding{
					ID:        fmt.Sprintf("broken_rule:%s:%s", g.Name, r.Name),
					Kind:      KindBrokenRule,
					Severity:  SeverityCritical,
					AlertName: r.Name,
					Group:     g.Name,
					Title:     KindTitle(KindBrokenRule),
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
		if s.Rule == nil || s.Rule.Duration > 0 || len(s.Episodes) == 0 {
			continue
		}
		out = append(out, Finding{
			ID:        findingID("missing_for", s),
			Kind:      KindMissingFor,
			Severity:  SeverityLow,
			AlertName: s.AlertName,
			Group:     s.Group,
			Title:     KindTitle(KindMissingFor),
			Evidence: fmt.Sprintf(
				"Rule has no `for:`; observed %d %s (median %s)",
				len(s.Episodes), Plural(len(s.Episodes), "episode", "episodes"), HumanDuration(s.MedianDuration),
			),
			Fix: "Set `for:` to require sustained breach before firing.",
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
				ID:        findingID("missing_severity", s),
				Kind:      KindMissingSeverity,
				Severity:  SeverityInfo,
				AlertName: s.AlertName,
				Group:     s.Group,
				Title:     KindTitle(KindMissingSeverity),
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
				ID:        findingID("missing_runbook", s),
				Kind:      KindMissingRunbook,
				Severity:  SeverityInfo,
				AlertName: s.AlertName,
				Group:     s.Group,
				Title:     KindTitle(KindMissingRunbook),
				Evidence:  "No annotations.runbook_url (or runbook) on the alerting rule.",
				Fix:       "Add annotations.runbook_url pointing to operator docs.",
			})
		}
	}
	return out
}

func detectMissingMetrics(snap *snapshot.Snapshot, cfg *config.Config) []Finding {
	metricAlerts := map[string][]string{}
	for _, g := range snap.Rules {
		if cfg != nil && cfg.ShouldIgnoreGroup(g.Name) {
			continue
		}
		for _, r := range g.Rules {
			if r.Type == "recording" || r.Name == "" {
				continue
			}
			if cfg != nil && cfg.ShouldIgnoreAlert(r.Name) {
				continue
			}
			names, err := prom.ExtractMetricSelectors(r.Query)
			if err != nil {
				continue
			}
			for _, name := range names {
				metricAlerts[name] = appendUnique(metricAlerts[name], r.Name)
			}
		}
	}
	var out []Finding
	for _, m := range snap.Missing {
		alerts := metricAlerts[m]
		alertName := ""
		evidence := fmt.Sprintf("Metric %q had no series near scan time (rules may never fire).", m)
		if len(alerts) == 1 {
			alertName = alerts[0]
			evidence = fmt.Sprintf("Metric %q (used by alert %s) had no series near scan time.", m, alertName)
		} else if len(alerts) > 1 {
			alertName = alerts[0]
			evidence = fmt.Sprintf("Metric %q (used by alerts %s) had no series near scan time.", m, strings.Join(alerts, ", "))
		}
		labels := map[string]string{"metric": m}
		if len(alerts) > 0 {
			labels["alerts"] = strings.Join(alerts, ",")
		}
		out = append(out, Finding{
			ID:        fmt.Sprintf("missing_metric:%s", m),
			Kind:      KindMissingMetric,
			Severity:  SeverityLow, // not HIGH — often intentional absent()/or vector(0)
			AlertName: alertName,
			Title:     KindTitle(KindMissingMetric),
			Evidence:  evidence,
			Fix:       "Fix the metric name, enable the exporter, or remove dead rules.",
			Labels:    labels,
		})
	}
	return out
}

func appendUnique(in []string, v string) []string {
	for _, x := range in {
		if x == v {
			return in
		}
	}
	return append(in, v)
}

// dedupeStackedFindings avoids flapping+noisy+short_lived all showing for the same alert in overview.
// Keeps the highest-severity volume finding among {flapping, frequent, short_lived, noisy}.
func dedupeStackedFindings(in []Finding) []Finding {
	type key struct{ alert, group string }
	best := map[key]Finding{}
	var others []Finding
	volumeKinds := map[Kind]bool{
		KindFlapping: true, KindFrequent: true, KindShortLived: true, KindNoisy: true,
	}
	for _, f := range in {
		if !volumeKinds[f.Kind] {
			others = append(others, f)
			continue
		}
		k := key{f.AlertName, f.Group}
		prev, ok := best[k]
		if !ok || findingPrefer(f, prev) {
			best[k] = f
		}
	}
	out := others
	for _, f := range best {
		out = append(out, f)
	}
	return out
}

func findingPrefer(a, b Finding) bool {
	// Prefer flapping > noisy > short_lived > frequent when severity ties.
	order := map[Kind]int{KindFlapping: 4, KindNoisy: 3, KindShortLived: 2, KindFrequent: 1}
	ra, rb := SeverityRank(a.Severity), SeverityRank(b.Severity)
	if ra != rb {
		return ra > rb
	}
	return order[a.Kind] > order[b.Kind]
}

func findingID(kind string, s AlertStats) string {
	if s.Group != "" {
		return fmt.Sprintf("%s:%s:%s", kind, s.Group, s.AlertName)
	}
	return fmt.Sprintf("%s:%s", kind, s.AlertName)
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

// TopOffenders returns up to n label sets by episode count for an alert.
// Label sets with zero firing episodes are omitted.
func TopOffenders(s AlertStats, n int) []LabelSetStats {
	var live []LabelSetStats
	for _, ls := range s.LabelSets {
		if len(ls.Episodes) == 0 {
			continue
		}
		live = append(live, ls)
	}
	if n <= 0 || n > len(live) {
		n = len(live)
	}
	if n == 0 {
		return nil
	}
	return live[:n]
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
