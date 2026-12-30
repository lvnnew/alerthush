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
	Start time.Time
	End   time.Time
}

func (e Episode) Duration() time.Duration {
	if e.End.Before(e.Start) {
		return 0
	}
	return e.End.Sub(e.Start)
}

// LabelSetStats aggregates episodes for one alertname + label fingerprint (excluding alertstate).
type LabelSetStats struct {
	Labels   map[string]string
	Episodes []Episode
	Pending  []Episode
}

// AlertStats is per-alertname rollup.
type AlertStats struct {
	AlertName string
	Group     string
	File      string
	Rule      *prom.Rule

	Episodes     []Episode
	PendingNever int // pending episodes with no overlapping/following fire
	LabelSets    []LabelSetStats
	DistinctSets int

	TotalFiring    time.Duration
	ShareFiring    float64 // 0..1 of analysis window
	MedianDuration time.Duration
	P75Duration    time.Duration
	MeanDuration   time.Duration

	// HourlyHistogram[0..23] = seconds firing in that hour-of-day (UTC).
	HourlyHistogram [24]float64
	// DailySpark is a coarse per-day firing share for sparklines (len = days in window).
	DailySpark []float64

	WindowStart time.Time
	WindowEnd   time.Time
	Step        time.Duration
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

	ruleIndex := indexRules(snap.Rules)

	// Group series by alertname + fingerprint (sans alertstate).
	type key struct {
		name string
		fp   string
	}
	type bucket struct {
		labels  map[string]string
		firing  []prom.Sample
		pending []prom.Sample
	}
	buckets := map[key]*bucket{}

	for _, s := range snap.Series {
		name := s.Metric["alertname"]
		if name == "" {
			continue
		}
		state := s.Metric["alertstate"]
		labels := copyLabels(s.Metric)
		delete(labels, "alertstate")
		fp := fingerprint(labels)
		k := key{name: name, fp: fp}
		b := buckets[k]
		if b == nil {
			b = &bucket{labels: labels}
			buckets[k] = b
		}
		switch state {
		case "pending":
			b.pending = append(b.pending, s.Values...)
		default:
			// treat missing or "firing" as firing samples
			b.firing = append(b.firing, s.Values...)
		}
	}

	byAlert := map[string]*AlertStats{}
	ensure := func(name string) *AlertStats {
		a := byAlert[name]
		if a == nil {
			a = &AlertStats{
				AlertName:   name,
				WindowStart: start,
				WindowEnd:   end,
				Step:        step,
			}
			if ri, ok := ruleIndex[name]; ok {
				a.Group = ri.Group
				a.File = ri.File
				r := ri.Rule
				a.Rule = &r
			}
			byAlert[name] = a
		}
		return a
	}

	for k, b := range buckets {
		a := ensure(k.name)
		fireEps := samplesToEpisodes(b.firing, step)
		pendEps := samplesToEpisodes(b.pending, step)
		ls := LabelSetStats{
			Labels:   b.labels,
			Episodes: fireEps,
			Pending:  pendEps,
		}
		a.LabelSets = append(a.LabelSets, ls)
		a.Episodes = append(a.Episodes, fireEps...)
		a.PendingNever += countPendingNeverFired(pendEps, fireEps)
	}

	// Also include alerting rules that never appear in ALERTS.
	for name, ri := range ruleIndex {
		ensure(name)
		_ = ri
	}

	out := make([]AlertStats, 0, len(byAlert))
	for _, a := range byAlert {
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
		a.DailySpark = dailySpark(a.Episodes, start, end)
		// Sort label sets by episode count desc.
		sort.Slice(a.LabelSets, func(i, j int) bool {
			return len(a.LabelSets[i].Episodes) > len(a.LabelSets[j].Episodes)
		})
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Episodes) != len(out[j].Episodes) {
			return len(out[i].Episodes) > len(out[j].Episodes)
		}
		return out[i].AlertName < out[j].AlertName
	})
	return out
}

type ruleInfo struct {
	Group string
	File  string
	Rule  prom.Rule
}

func indexRules(groups []prom.RuleGroup) map[string]ruleInfo {
	out := map[string]ruleInfo{}
	for _, g := range groups {
		for _, r := range g.Rules {
			if r.Type == "recording" {
				continue
			}
			if r.Name == "" {
				continue
			}
			out[r.Name] = ruleInfo{Group: g.Name, File: g.File, Rule: r}
		}
	}
	return out
}

func samplesToEpisodes(samples []prom.Sample, step time.Duration) []Episode {
	if len(samples) == 0 {
		return nil
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].T.Before(samples[j].T) })
	if step <= 0 {
		step = time.Minute
	}
	// Merge samples that are contiguous within ~2 steps. Trust the query step so
	// sparse flaps (period >> step) stay as separate episodes.
	gap := step * 2
	var eps []Episode
	var cur *Episode
	for _, s := range samples {
		if s.V == 0 {
			if cur != nil {
				eps = append(eps, *cur)
				cur = nil
			}
			continue
		}
		if cur == nil {
			cur = &Episode{Start: s.T, End: s.T.Add(step)}
			continue
		}
		if s.T.Sub(cur.End) <= gap {
			cur.End = s.T.Add(step)
		} else {
			eps = append(eps, *cur)
			cur = &Episode{Start: s.T, End: s.T.Add(step)}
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
			// pending that leads into firing within a short grace, or overlaps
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
			lo := e.Start
			hi := e.End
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

// FormatLabels renders a short label set for display.
func FormatLabels(labels map[string]string) string {
	parts := make([]string, 0, len(labels))
	for k, v := range labels {
		if k == "alertname" {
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
