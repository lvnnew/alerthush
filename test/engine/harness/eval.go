package harness

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/model/timestamp"
	"github.com/prometheus/prometheus/model/value"
	"github.com/prometheus/prometheus/promql"
	"github.com/prometheus/prometheus/promql/parser"
	"github.com/prometheus/prometheus/rules"
	"github.com/prometheus/prometheus/tsdb"
	"github.com/prometheus/prometheus/tsdb/chunkenc"
)

// Episode is one firing window in engine ground truth.
type Episode struct {
	Start time.Time
	End   time.Time
}

// CaseResult summarizes engine episode counts for one case.
type CaseResult struct {
	Name             string
	Group            string
	Interval         time.Duration
	For              time.Duration
	Keep             time.Duration
	KindHint         string
	WantMaterial     bool
	EpisodesBefore   int
	EpisodeDurations []time.Duration
	BySeries         map[string]int
	PendingSamples   int
	FiringSamples    int
	StaleMarkers     int
}

// PatchSpec is a deterministic for/keep change for engine re-eval.
type PatchSpec struct {
	For  time.Duration
	Keep time.Duration
}

// DefaultWindow is the standard analysis window for regression tests.
const DefaultWindow = 7 * 24 * time.Hour

// FixedEnd matches the QA harness GT snapshot for stable episode counts.
var FixedEnd = time.Date(2026, 12, 30, 22, 28, 0, 0, time.UTC)

// RunCasePipeline writes metrics, evaluates rules into a TSDB, and returns results.
func RunCasePipeline(dir string, start, end time.Time, cases []Case) (*tsdb.DB, []CaseResult, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	if err := WriteMetricsTSDB(filepath.Join(dir, "metrics_tsdb"), start, end, cases); err != nil {
		return nil, nil, err
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	alertsDir := filepath.Join(dir, "alerts_tsdb")
	alertsDB, err := evalAll(filepath.Join(dir, "metrics_tsdb"), alertsDir, start, end, cases, nil, logger)
	if err != nil {
		return nil, nil, err
	}
	var results []CaseResult
	for _, c := range cases {
		cr, err := CountFromTSDB(alertsDB, start, end, c)
		if err != nil {
			alertsDB.Close()
			return nil, nil, err
		}
		results = append(results, cr)
	}
	return alertsDB, results, nil
}

// ApplyPatch returns a copy of cases with one alert's for/keep replaced.
func ApplyPatch(cases []Case, name string, p PatchSpec) []Case {
	out := make([]Case, len(cases))
	copy(out, cases)
	for i := range out {
		if out[i].Name == name {
			out[i].For = p.For
			out[i].Keep = p.Keep
		}
	}
	return out
}

// SnapshotFromTSDB builds an alerthush snapshot from engine ALERTS output.
func SnapshotFromTSDB(db *tsdb.DB, start, end time.Time, cases []Case, step time.Duration) (*snapshot.Snapshot, error) {
	series, err := readALERTSSeries(db, start, end)
	if err != nil {
		return nil, err
	}
	return &snapshot.Snapshot{
		SchemaVersion: snapshot.SchemaVersion,
		ToolVersion:   "engine-harness",
		CreatedAt:     time.Now().UTC(),
		Source:        snapshot.SourceMeta{URL: "engine://local"},
		Window: snapshot.WindowMeta{
			Requested: end.Sub(start),
			Start:     start,
			End:       end,
			Step:      step,
		},
		Rules:  RuleGroupsFromCases(cases),
		Series: series,
		Notes:  []string{"generated from Prometheus rules engine harness"},
	}, nil
}

// RuleGroupsFromCases converts harness cases to prom.RuleGroup entries.
func RuleGroupsFromCases(cases []Case) []prom.RuleGroup {
	type key struct{ name, file string }
	seen := map[key]*prom.RuleGroup{}
	var order []key
	for _, c := range cases {
		k := key{name: c.Group, file: "engine_rules.yml"}
		g := seen[k]
		if g == nil {
			g = &prom.RuleGroup{
				Name:     c.Group,
				File:     k.file,
				Interval: c.Interval.Seconds(),
			}
			seen[k] = g
			order = append(order, k)
		}
		r := prom.Rule{
			Name:        c.Name,
			Query:       c.Metric + " == 0",
			Duration:    c.For.Seconds(),
			KeepFiring:  c.Keep.Seconds(),
			Labels:      map[string]string{"severity": c.Severity},
			Annotations: map[string]string{"summary": "qa " + c.Name},
			Type:        "alerting",
			State:       "inactive",
			Health:      "ok",
		}
		g.Rules = append(g.Rules, r)
	}
	out := make([]prom.RuleGroup, 0, len(order))
	for _, k := range order {
		out = append(out, *seen[k])
	}
	return out
}

func readALERTSSeries(db *tsdb.DB, start, end time.Time) ([]prom.Series, error) {
	q, err := db.Querier(timestamp.FromTime(start.Add(-time.Hour)), timestamp.FromTime(end.Add(time.Hour)))
	if err != nil {
		return nil, err
	}
	defer q.Close()

	matcher := labels.MustNewMatcher(labels.MatchEqual, "__name__", "ALERTS")
	ss := q.Select(context.Background(), false, nil, matcher)
	var out []prom.Series
	for ss.Next() {
		s := ss.At()
		ls := s.Labels()
		metric := map[string]string{}
		ls.Range(func(l labels.Label) {
			metric[l.Name] = l.Value
		})
		var values []prom.Sample
		it := s.Iterator(nil)
		for it.Next() == chunkenc.ValFloat {
			ts, v := it.At()
			t := timestamp.Time(ts)
			if t.Before(start) || !t.Before(end) {
				continue
			}
			if value.IsStaleNaN(v) {
				continue
			}
			values = append(values, prom.Sample{T: t, V: v})
		}
		if err := it.Err(); err != nil {
			return nil, err
		}
		if len(values) > 0 {
			out = append(out, prom.Series{Metric: metric, Values: values})
		}
	}
	if err := ss.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func WriteMetricsTSDB(dir string, start, end time.Time, cases []Case) error {
	_ = os.RemoveAll(dir)
	db, err := tsdb.Open(dir, nil, nil, tsdb.DefaultOptions(), nil)
	if err != nil {
		return err
	}
	defer db.Close()

	step := 30 * time.Second
	type seriesRef struct {
		lbls labels.Labels
		c    Case
		s    SeriesSpec
	}
	var refs []seriesRef
	for _, c := range cases {
		for _, s := range c.Series {
			refs = append(refs, seriesRef{
				lbls: labels.FromMap(merge(map[string]string{"__name__": c.Metric}, s.Labels)),
				c:    c,
				s:    s,
			})
		}
	}
	app := db.Appender(context.Background())
	samples := 0
	commitEvery := 100000
	for t := start; t.Before(end); t = t.Add(step) {
		ts := timestamp.FromTime(t)
		off := t.Sub(start)
		for _, ref := range refs {
			if inGap(off, ref.c.RestartGaps) {
				continue
			}
			v := 1.0
			if condTrue(off, ref.s.Windows) {
				v = 0
			}
			if _, err := app.Append(0, ref.lbls, ts, v); err != nil {
				_ = app.Rollback()
				return fmt.Errorf("append %s at %s: %w", ref.c.Metric, t, err)
			}
			samples++
		}
		if samples >= commitEvery {
			if err := app.Commit(); err != nil {
				return err
			}
			app = db.Appender(context.Background())
			samples = 0
		}
	}
	return app.Commit()
}

func evalAll(metricsDir, alertsDir string, start, end time.Time, cases []Case, ext map[string]string, logger *slog.Logger) (*tsdb.DB, error) {
	metrics, err := tsdb.Open(metricsDir, nil, nil, &tsdb.Options{
		RetentionDuration: int64((30 * 24 * time.Hour) / time.Millisecond),
		MinBlockDuration:  int64((2 * time.Hour) / time.Millisecond),
		MaxBlockDuration:  int64((2 * time.Hour) / time.Millisecond),
	}, nil)
	if err != nil {
		return nil, err
	}
	defer metrics.Close()

	_ = os.RemoveAll(alertsDir)
	_ = os.MkdirAll(alertsDir, 0o755)
	alerts, err := tsdb.Open(alertsDir, nil, nil, tsdb.DefaultOptions(), nil)
	if err != nil {
		return nil, err
	}

	eng := promql.NewEngine(promql.EngineOpts{
		Logger:                   logger,
		MaxSamples:               50_000_000,
		Timeout:                  2 * time.Minute,
		LookbackDelta:            30 * time.Second,
		EnableAtModifier:         true,
		EnableNegativeOffset:     true,
		NoStepSubqueryIntervalFn: func(int64) int64 { return int64(time.Minute / time.Millisecond) },
	})
	q := rules.EngineQueryFunc(eng, metrics)

	type activeRule struct {
		c    Case
		rule *rules.AlertingRule
		next time.Time
	}
	var actives []*activeRule
	for _, c := range cases {
		expr, err := parser.ParseExpr(c.Metric + " == 0")
		if err != nil {
			alerts.Close()
			return nil, err
		}
		extL := labels.EmptyLabels()
		if ext != nil {
			extL = labels.FromMap(ext)
		}
		r := rules.NewAlertingRule(
			c.Name, expr, c.For, c.Keep,
			labels.FromStrings("severity", c.Severity),
			labels.FromStrings("summary", "qa "+c.Name),
			extL, "", true, logger,
		)
		actives = append(actives, &activeRule{c: c, rule: r, next: start})
	}

	app := alerts.Appender(context.Background())
	flush := func() error {
		if err := app.Commit(); err != nil {
			return err
		}
		app = alerts.Appender(context.Background())
		return nil
	}

	prev := map[string]map[uint64]labels.Labels{}

	minStep := 5 * time.Minute
	for _, a := range actives {
		if a.c.Interval < minStep {
			minStep = a.c.Interval
		}
	}

	for t := start; !t.After(end); t = t.Add(minStep) {
		for _, a := range actives {
			if t.Before(a.next) {
				continue
			}
			a.next = t.Add(a.c.Interval)

			if inGap(t.Sub(start), a.c.RestartGaps) {
				if old := prev[a.c.Name]; old != nil {
					for _, ls := range old {
						if _, err := app.Append(0, ls, timestamp.FromTime(t), math.Float64frombits(value.StaleNaN)); err != nil {
							alerts.Close()
							return nil, err
						}
					}
				}
				expr, _ := parser.ParseExpr(a.c.Metric + " == 0")
				a.rule = rules.NewAlertingRule(
					a.c.Name, expr, a.c.For, a.c.Keep,
					labels.FromStrings("severity", a.c.Severity),
					labels.FromStrings("summary", "qa "+a.c.Name),
					labels.EmptyLabels(), "", true, logger,
				)
				prev[a.c.Name] = map[uint64]labels.Labels{}
				continue
			}

			vec, err := a.rule.Eval(context.Background(), 0, t, q, nil, 0)
			if err != nil {
				alerts.Close()
				return nil, fmt.Errorf("eval %s at %s: %w", a.c.Name, t, err)
			}
			cur := map[uint64]labels.Labels{}
			for _, s := range vec {
				if s.Metric.Get("__name__") != "ALERTS" {
					continue
				}
				fp := s.Metric.Hash()
				cur[fp] = s.Metric
				if _, err := app.Append(0, s.Metric, s.T, s.F); err != nil {
					alerts.Close()
					return nil, err
				}
			}
			if old := prev[a.c.Name]; old != nil {
				for fp, ls := range old {
					if _, ok := cur[fp]; !ok {
						if _, err := app.Append(0, ls, timestamp.FromTime(t), math.Float64frombits(value.StaleNaN)); err != nil {
							alerts.Close()
							return nil, err
						}
					}
				}
			}
			prev[a.c.Name] = cur
		}
		if t.Unix()%3600 < int64(minStep.Seconds()) {
			if err := flush(); err != nil {
				alerts.Close()
				return nil, err
			}
		}
	}
	if err := flush(); err != nil {
		alerts.Close()
		return nil, err
	}
	return alerts, nil
}

// CountFromTSDB reconstructs firing episodes using the rule evaluation interval.
func CountFromTSDB(db *tsdb.DB, start, end time.Time, c Case) (CaseResult, error) {
	q, err := db.Querier(timestamp.FromTime(start.Add(-time.Hour)), timestamp.FromTime(end.Add(time.Hour)))
	if err != nil {
		return CaseResult{}, err
	}
	defer q.Close()

	matcher := labels.MustNewMatcher(labels.MatchEqual, "__name__", "ALERTS")
	nameM := labels.MustNewMatcher(labels.MatchEqual, "alertname", c.Name)
	ss := q.Select(context.Background(), false, nil, matcher, nameM)
	seriesSamples := map[uint64][]promSample{}
	byLabels := map[uint64]labels.Labels{}
	pendingN, firingN, staleN := 0, 0, 0

	for ss.Next() {
		s := ss.At()
		ls := s.Labels()
		fp := ls.Hash()
		byLabels[fp] = ls
		it := s.Iterator(nil)
		for it.Next() == chunkenc.ValFloat {
			ts, v := it.At()
			if value.IsStaleNaN(v) {
				staleN++
				seriesSamples[fp] = append(seriesSamples[fp], promSample{T: ts, V: math.NaN(), Stale: true})
				continue
			}
			state := ls.Get("alertstate")
			if state == "pending" {
				pendingN++
			} else if state == "firing" {
				firingN++
			}
			seriesSamples[fp] = append(seriesSamples[fp], promSample{T: ts, V: v})
		}
		if err := it.Err(); err != nil {
			return CaseResult{}, err
		}
	}
	if err := ss.Err(); err != nil {
		return CaseResult{}, err
	}

	step := c.Interval
	if step <= 0 {
		step = time.Minute
	}
	// Match alerthush: a missing sample at the next eval tick means resolved.
	// Do not glue across 2×interval gaps (that inflated always_firing / episode merges).
	gapTol := step
	total := 0
	bySeries := map[string]int{}
	var durs []time.Duration
	for fp, samples := range seriesSamples {
		ls := byLabels[fp]
		if ls.Get("alertstate") != "firing" {
			continue
		}
		sort.Slice(samples, func(i, j int) bool { return samples[i].T < samples[j].T })
		var eps []Episode
		var cur *Episode
		for _, s := range samples {
			if s.Stale || math.IsNaN(s.V) || s.V == 0 {
				if cur != nil {
					eps = append(eps, *cur)
					cur = nil
				}
				continue
			}
			tm := timestamp.Time(s.T)
			if cur == nil {
				cur = &Episode{Start: tm, End: tm.Add(step)}
				continue
			}
			if tm.Sub(cur.End) <= gapTol {
				cur.End = tm.Add(step)
			} else {
				eps = append(eps, *cur)
				cur = &Episode{Start: tm, End: tm.Add(step)}
			}
		}
		if cur != nil {
			eps = append(eps, *cur)
		}
		n := 0
		for _, e := range eps {
			if e.End.Before(start) || !e.Start.Before(end) {
				continue
			}
			n++
			durs = append(durs, e.End.Sub(e.Start))
		}
		total += n
		bySeries[labelsKey(ls)] = n
	}
	sort.Slice(durs, func(i, j int) bool { return durs[i] < durs[j] })

	return CaseResult{
		Name:             c.Name,
		Group:            c.Group,
		Interval:         c.Interval,
		For:              c.For,
		Keep:             c.Keep,
		KindHint:         c.KindHint,
		WantMaterial:     c.WantMaterial,
		EpisodesBefore:   total,
		EpisodeDurations: durs,
		BySeries:         bySeries,
		PendingSamples:   pendingN,
		FiringSamples:    firingN,
		StaleMarkers:     staleN,
	}, nil
}

type promSample struct {
	T     int64
	V     float64
	Stale bool
}

func labelsKey(ls labels.Labels) string {
	var b strings.Builder
	ls.Range(func(l labels.Label) {
		if l.Name == "__name__" || l.Name == "alertstate" {
			return
		}
		b.WriteString(l.Name)
		b.WriteByte('=')
		b.WriteString(l.Value)
		b.WriteByte(',')
	})
	return b.String()
}

func condTrue(off time.Duration, windows [][2]time.Duration) bool {
	for _, w := range windows {
		if off >= w[0] && off < w[1] {
			return true
		}
	}
	return false
}

func inGap(off time.Duration, gaps [][2]time.Duration) bool {
	for _, g := range gaps {
		if off >= g[0] && off < g[1] {
			return true
		}
	}
	return false
}

func merge(a, b map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}
