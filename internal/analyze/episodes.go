package analyze

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

// Episode is a contiguous firing (or pending) period for one label set.
type Episode struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func (e Episode) Duration() time.Duration {
	if e.End.Before(e.Start) {
		return 0
	}
	return e.End.Sub(e.Start)
}

// LabelSetStats aggregates episodes for one alertname + label fingerprint (excluding alertstate).
type LabelSetStats struct {
	Labels   map[string]string `json:"labels"`
	Episodes []Episode         `json:"episodes"`
	Pending  []Episode         `json:"pending,omitempty"`
}

// AlertStats is per-alert rollup (alertname, optionally scoped to a rule group).
type AlertStats struct {
	AlertName string     `json:"alert_name"`
	Group     string     `json:"group,omitempty"`
	File      string     `json:"file,omitempty"`
	Rule      *prom.Rule `json:"rule,omitempty"`

	// Ambiguous is true when the same alert name exists in multiple groups
	// and series could not be attributed uniquely — recommendations are skipped.
	Ambiguous bool     `json:"ambiguous,omitempty"`
	Groups    []string `json:"groups,omitempty"`

	Episodes     []Episode       `json:"episodes"`
	PendingNever int             `json:"pending_never"`
	LabelSets    []LabelSetStats `json:"label_sets"`
	DistinctSets int             `json:"distinct_sets"`

	TotalFiring    time.Duration `json:"total_firing_ns"`
	ShareFiring    float64       `json:"share_firing"`
	MedianDuration time.Duration `json:"median_duration_ns"`
	P75Duration    time.Duration `json:"p75_duration_ns"`
	MeanDuration   time.Duration `json:"mean_duration_ns"`
	MedianGap      time.Duration `json:"median_gap_ns"`

	HourlyHistogram [24]float64 `json:"hourly_histogram"`
	DailySpark      []float64   `json:"daily_spark"` // episode counts per day
	DailyShare      []float64   `json:"daily_share,omitempty"`

	WindowStart time.Time     `json:"window_start"`
	WindowEnd   time.Time     `json:"window_end"`
	Step        time.Duration `json:"step_ns"`
	// EvalInterval is the rule group's evaluation interval (0 if unknown).
	EvalInterval time.Duration `json:"eval_interval_ns,omitempty"`
}

type ruleInfo struct {
	Group    string
	File     string
	Interval float64
	Rule     prom.Rule
}

// BuildStats reconstructs episodes and per-alert stats from a snapshot.
func BuildStats(snap *snapshot.Snapshot) []AlertStats {
	if snap == nil {
		return nil
	}
	start := snap.Window.Start
	end := snap.Window.End
	if !snap.Window.AvailableStart.IsZero() && snap.Window.AvailableStart.After(start) {
		start = snap.Window.AvailableStart
	}
	step := snap.Window.Step
	if step <= 0 {
		step = time.Minute
	}
	window := end.Sub(start)
	if window <= 0 {
		window = time.Second
	}

	rulesByName := indexRulesMulti(snap.Rules)

	type seriesKey struct {
		name string
		fp   string
	}
	type bucket struct {
		labels  map[string]string
		firing  []prom.Sample
		pending []prom.Sample
	}
	buckets := map[seriesKey]*bucket{}

	for _, s := range snap.Series {
		name := s.Metric["alertname"]
		if name == "" {
			continue
		}
		state := s.Metric["alertstate"]
		labels := copyLabels(s.Metric)
		delete(labels, "alertstate")
		delete(labels, "__name__")
		fp := fingerprint(labels)
		k := seriesKey{name: name, fp: fp}
		b := buckets[k]
		if b == nil {
			b = &bucket{labels: labels}
			buckets[k] = b
		}
		switch state {
		case "pending":
			b.pending = append(b.pending, s.Values...)
		default:
			b.firing = append(b.firing, s.Values...)
		}
	}

	// Build one AlertStats per (alertname, group) when attributable; else ambiguous.
	type alertKey struct {
		name  string
		group string // "" for ambiguous / single
	}
	byAlert := map[alertKey]*AlertStats{}

	ensure := func(name, group string, ri *ruleInfo, ambiguous bool, groups []string) *AlertStats {
		k := alertKey{name: name, group: group}
		a := byAlert[k]
		if a == nil {
			a = &AlertStats{
				AlertName:   name,
				Group:       group,
				Ambiguous:   ambiguous,
				Groups:      groups,
				WindowStart: start,
				WindowEnd:   end,
				Step:        step,
			}
			if ri != nil {
				a.File = ri.File
				r := ri.Rule
				a.Rule = &r
				if a.Group == "" {
					a.Group = ri.Group
				}
				if ri.Interval > 0 {
					a.EvalInterval = time.Duration(ri.Interval * float64(time.Second))
				}
			}
			byAlert[k] = a
		}
		return a
	}

	for sk, b := range buckets {
		rules := rulesByName[sk.name]
		var target *AlertStats
		switch len(rules) {
		case 0:
			target = ensure(sk.name, "", nil, false, nil)
		case 1:
			ri := rules[0]
			target = ensure(sk.name, ri.Group, &ri, false, nil)
		default:
			match := matchRuleByLabels(rules, b.labels)
			if match != nil {
				target = ensure(sk.name, match.Group, match, false, nil)
			} else {
				var groups []string
				for _, r := range rules {
					groups = append(groups, r.Group)
				}
				target = ensure(sk.name, "", nil, true, groups)
			}
		}
		eval := target.EvalInterval
		fireEps := samplesToEpisodes(b.firing, step, eval)
		pendEps := samplesToEpisodes(b.pending, step, eval)
		ls := LabelSetStats{Labels: b.labels, Episodes: fireEps, Pending: pendEps}
		target.LabelSets = append(target.LabelSets, ls)
		target.Episodes = append(target.Episodes, fireEps...)
		target.PendingNever += countPendingNeverFired(pendEps, fireEps)
	}

	// Rules with no ALERTS series.
	for name, rules := range rulesByName {
		for _, ri := range rules {
			k := alertKey{name: name, group: ri.Group}
			if len(rules) > 1 {
				// Only ensure per-group if not already present as ambiguous catch-all.
				if _, ok := byAlert[alertKey{name: name, group: ""}]; ok {
					continue
				}
			}
			if _, ok := byAlert[k]; ok {
				continue
			}
			if len(rules) == 1 {
				ensure(name, ri.Group, &ri, false, nil)
			} else {
				// Multi-group with no series: create one entry per group (never_fired).
				r := ri
				ensure(name, ri.Group, &r, false, nil)
			}
		}
	}

	out := make([]AlertStats, 0, len(byAlert))
	for _, a := range byAlert {
		finalizeStats(a, window)
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Episodes) != len(out[j].Episodes) {
			return len(out[i].Episodes) > len(out[j].Episodes)
		}
		if out[i].AlertName != out[j].AlertName {
			return out[i].AlertName < out[j].AlertName
		}
		return out[i].Group < out[j].Group
	})
	return out
}

func finalizeStats(a *AlertStats, window time.Duration) {
	a.DistinctSets = len(a.LabelSets)
	sort.Slice(a.Episodes, func(i, j int) bool {
		return a.Episodes[i].Start.Before(a.Episodes[j].Start)
	})
	merged := mergeEpisodes(a.Episodes)
	var total time.Duration
	for _, e := range merged {
		total += e.Duration()
		accumulateHourly(&a.HourlyHistogram, e)
	}
	durs := make([]time.Duration, 0, len(a.Episodes))
	for _, e := range a.Episodes {
		durs = append(durs, e.Duration())
	}
	a.TotalFiring = total
	a.ShareFiring = float64(total) / float64(window)
	if a.ShareFiring > 1 {
		a.ShareFiring = 1
	}
	a.MedianDuration = percentileDuration(durs, 0.5)
	a.P75Duration = percentileDuration(durs, 0.75)
	if len(durs) > 0 {
		var sum time.Duration
		for _, d := range durs {
			sum += d
		}
		a.MeanDuration = sum / time.Duration(len(durs))
	}
	// Gaps must be measured per label set — interleaving concurrent instances
	// would otherwise look like flapping.
	var gaps []time.Duration
	if len(a.LabelSets) > 0 {
		for _, ls := range a.LabelSets {
			gaps = append(gaps, interEpisodeGaps(ls.Episodes)...)
		}
	} else {
		gaps = interEpisodeGaps(a.Episodes)
	}
	a.MedianGap = percentileDuration(gaps, 0.5)
	a.DailySpark = dailyEpisodeCounts(a.Episodes, a.WindowStart, a.WindowEnd)
	a.DailyShare = dailySpark(mergeEpisodes(a.Episodes), a.WindowStart, a.WindowEnd)
	sort.Slice(a.LabelSets, func(i, j int) bool {
		return len(a.LabelSets[i].Episodes) > len(a.LabelSets[j].Episodes)
	})
}

func indexRulesMulti(groups []prom.RuleGroup) map[string][]ruleInfo {
	out := map[string][]ruleInfo{}
	seen := map[string]struct{}{} // dedupe identical HA replica rules
	for _, g := range groups {
		for _, r := range g.Rules {
			if r.Type == "recording" || r.Name == "" {
				continue
			}
			key := ruleIdentity(g.Name, r)
			if _, ok := seen[key]; ok {
				continue
			}
			// Also dedupe across replica groups: same name+expr+labels ignoring group/file.
			cross := ruleIdentity("", r)
			if _, ok := seen["*|"+cross]; ok {
				// Identical rule already indexed from another group (HA pair).
				continue
			}
			seen[key] = struct{}{}
			seen["*|"+cross] = struct{}{}
			out[r.Name] = append(out[r.Name], ruleInfo{Group: g.Name, File: g.File, Interval: g.Interval, Rule: r})
		}
	}
	return out
}

func ruleIdentity(group string, r prom.Rule) string {
	parts := make([]string, 0, 4+len(r.Labels))
	parts = append(parts, group, r.Name, r.Query)
	keys := make([]string, 0, len(r.Labels))
	for k := range r.Labels {
		if k == "replica" || k == "prometheus_replica" || k == "thanos_ruler_replica" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, k+"="+r.Labels[k])
	}
	return strings.Join(parts, "\x00")
}

func matchRuleByLabels(rules []ruleInfo, seriesLabels map[string]string) *ruleInfo {
	var matches []ruleInfo
	for _, ri := range rules {
		if labelsSubset(ri.Rule.Labels, seriesLabels) {
			matches = append(matches, ri)
		}
	}
	if len(matches) == 1 {
		m := matches[0]
		return &m
	}
	// If rule labels are empty on all, cannot distinguish.
	return nil
}

func labelsSubset(rule, series map[string]string) bool {
	if len(rule) == 0 {
		return false // empty rule labels never uniquely match
	}
	for k, v := range rule {
		if series[k] != v {
			return false
		}
	}
	return true
}

// samplesToEpisodes builds contiguous episodes from range-query samples.
// A missing sample at the next resolution tick means the alert resolved —
// we do NOT glue across gaps of 2–3×step (that false-merged flaps into always_firing).
// When the rule evaluation interval is coarser than the query step, resolution
// follows the interval so sparse eval writes are not over-counted.
func samplesToEpisodes(samples []prom.Sample, step, evalInterval time.Duration) []Episode {
	if len(samples) == 0 {
		return nil
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].T.Before(samples[j].T) })
	if step <= 0 {
		step = time.Minute
	}
	res := step
	if evalInterval > res {
		res = evalInterval
	}
	var eps []Episode
	var cur *Episode
	for _, s := range samples {
		// Zero / non-firing samples (and NaNs dropped upstream) break episodes.
		if s.V == 0 || math.IsNaN(s.V) {
			if cur != nil {
				eps = append(eps, *cur)
				cur = nil
			}
			continue
		}
		if cur == nil {
			cur = &Episode{Start: s.T, End: s.T.Add(res)}
			continue
		}
		// Continue only when this sample falls at or before the expected end
		// (one resolution tick after the last sample). Anything later is a gap.
		if !s.T.After(cur.End) {
			nextEnd := s.T.Add(res)
			if nextEnd.After(cur.End) {
				cur.End = nextEnd
			}
		} else {
			eps = append(eps, *cur)
			cur = &Episode{Start: s.T, End: s.T.Add(res)}
		}
	}
	if cur != nil {
		eps = append(eps, *cur)
	}
	return eps
}

func mergeEpisodes(eps []Episode) []Episode {
	if len(eps) == 0 {
		return nil
	}
	cp := append([]Episode(nil), eps...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].Start.Before(cp[j].Start) })
	out := []Episode{cp[0]}
	for i := 1; i < len(cp); i++ {
		last := &out[len(out)-1]
		if cp[i].Start.Before(last.End) || cp[i].Start.Equal(last.End) {
			if cp[i].End.After(last.End) {
				last.End = cp[i].End
			}
			continue
		}
		out = append(out, cp[i])
	}
	return out
}

func countPendingNeverFired(pending, firing []Episode) int {
	n := 0
	for _, p := range pending {
		found := false
		for _, f := range firing {
			if f.Start.Before(p.End.Add(10*time.Minute)) && f.End.After(p.Start) {
				found = true
				break
			}
		}
		if !found {
			n++
		}
	}
	return n
}

func accumulateHourly(hist *[24]float64, e Episode) {
	t := e.Start
	for t.Before(e.End) {
		next := t.Truncate(time.Hour).Add(time.Hour)
		if next.After(e.End) {
			next = e.End
		}
		hist[t.UTC().Hour()] += next.Sub(t).Seconds()
		t = next
	}
}

func dailyEpisodeCounts(eps []Episode, start, end time.Time) []float64 {
	if !end.After(start) {
		return nil
	}
	days := int(math.Ceil(end.Sub(start).Hours() / 24))
	if days < 1 {
		days = 1
	}
	if days > 90 {
		days = 90
	}
	out := make([]float64, days)
	dayDur := 24 * time.Hour
	for _, e := range eps {
		if !e.End.After(start) || !e.Start.Before(end) {
			continue
		}
		t := e.Start
		if t.Before(start) {
			t = start
		}
		idx := int(t.Sub(start) / dayDur)
		if idx < 0 {
			idx = 0
		}
		if idx >= days {
			idx = days - 1
		}
		out[idx]++
	}
	return out
}

func dailySpark(eps []Episode, start, end time.Time) []float64 {
	if !end.After(start) {
		return nil
	}
	days := int(math.Ceil(end.Sub(start).Hours() / 24))
	if days < 1 {
		days = 1
	}
	if days > 90 {
		days = 90
	}
	out := make([]float64, days)
	dayDur := 24 * time.Hour
	for i := 0; i < days; i++ {
		d0 := start.Add(time.Duration(i) * dayDur)
		d1 := d0.Add(dayDur)
		if d1.After(end) {
			d1 = end
		}
		var fire time.Duration
		for _, e := range eps {
			lo, hi := e.Start, e.End
			if hi.Before(d0) || lo.After(d1) {
				continue
			}
			if lo.Before(d0) {
				lo = d0
			}
			if hi.After(d1) {
				hi = d1
			}
			fire += hi.Sub(lo)
		}
		denom := d1.Sub(d0)
		if denom > 0 {
			out[i] = float64(fire) / float64(denom)
		}
	}
	return out
}

func percentileDuration(durs []time.Duration, p float64) time.Duration {
	if len(durs) == 0 {
		return 0
	}
	cp := append([]time.Duration(nil), durs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	if p <= 0 {
		return cp[0]
	}
	if p >= 1 {
		return cp[len(cp)-1]
	}
	idx := int(math.Ceil(p*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func copyLabels(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func fingerprint(labels map[string]string) string {
	parts := make([]string, 0, len(labels))
	for k, v := range labels {
		parts = append(parts, k+"="+v)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

// FormatLabels renders a short label set for display (hides alertname and __name__).
func FormatLabels(labels map[string]string) string {
	parts := make([]string, 0, len(labels))
	for k, v := range labels {
		if k == "alertname" || k == "__name__" {
			continue
		}
		parts = append(parts, k+"="+v)
	}
	sort.Strings(parts)
	if len(parts) == 0 {
		return "{}"
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// DisplayName returns alertname, optionally with group when disambiguating.
func (s AlertStats) DisplayName() string {
	if s.Group != "" && (s.Ambiguous || s.Group != "") {
		// Only append group when useful — always show when Group set for multi-group clarity.
		return s.AlertName
	}
	return s.AlertName
}
