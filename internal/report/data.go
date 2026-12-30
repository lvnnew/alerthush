package report

import (
	"fmt"
	"time"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

// Data is the JSON payload embedded in the HTML report.
type Data struct {
	Title       string       `json:"title"`
	GeneratedAt string       `json:"generated_at"`
	ToolVersion string       `json:"tool_version"`
	SourceURL   string       `json:"source_url"`
	Window      Window       `json:"window"`
	Notes       []string     `json:"notes"`
	ApproxNote  string       `json:"approx_note"`
	Summary     Summary      `json:"summary"`
	Alerts      []AlertRow   `json:"alerts"`
	Findings    []FindingRow `json:"findings"`
	Timeline    []TimelinePt `json:"timeline"`
}

type Window struct {
	Start        string `json:"start"`
	End          string `json:"end"`
	StartHuman   string `json:"start_human"`
	EndHuman     string `json:"end_human"`
	Requested    string `json:"requested"`
	HistoryShort bool   `json:"history_short"`
	HistoryNote  string `json:"history_note"`
}

type Summary struct {
	Alerts              int            `json:"alerts"`
	Episodes            int            `json:"episodes"`
	Findings            int            `json:"findings"`
	BySeverity          map[string]int `json:"by_severity"`
	NoiseReduction      string         `json:"noise_reduction,omitempty"`
	EpisodesAvoidable   int            `json:"episodes_avoidable,omitempty"`
	NoiseReductionShare float64        `json:"noise_reduction_share,omitempty"`
}

type AlertRow struct {
	Name         string     `json:"name"`
	Group        string     `json:"group"`
	Episodes     int        `json:"episodes"`
	Share        float64    `json:"share"`
	Median       string     `json:"median"`
	Cardinality  int        `json:"cardinality"`
	PendingNever int        `json:"pending_never"`
	Spark        []float64  `json:"spark"`
	DailyShare   []float64  `json:"daily_share,omitempty"`
	Hourly       []float64  `json:"hourly"`
	Expr         string     `json:"expr,omitempty"`
	For          string     `json:"for,omitempty"`
	Health       string     `json:"health,omitempty"`
	Offenders    []Offender `json:"offenders,omitempty"`
	EpisodeMarks []Mark     `json:"episode_marks,omitempty"`
}

type Mark struct {
	Start float64 `json:"start"` // 0..1 across window
	End   float64 `json:"end"`
}

type Offender struct {
	Labels   string `json:"labels"`
	Episodes int    `json:"episodes"`
}

type FindingRow struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	KindTitle      string `json:"kind_title"`
	Severity       string `json:"severity"`
	Alert          string `json:"alert"`
	Title          string `json:"title"`
	Evidence       string `json:"evidence"`
	Fix            string `json:"fix"`
	Recommendation string `json:"recommendation,omitempty"`
	Details        string `json:"details,omitempty"`
	NoiseReduction string `json:"noise_reduction,omitempty"`
	DetectionDelay string `json:"detection_delay,omitempty"`
	Honest         string `json:"honest,omitempty"`
	Snippet        string `json:"snippet,omitempty"`
}

type TimelinePt struct {
	T      string `json:"t"`
	THuman string `json:"t_human"`
	Count  int    `json:"count"`
}

// Build constructs report data from analysis.
func Build(snap *snapshot.Snapshot, res *analyze.Result, toolVersion string) Data {
	by := map[string]int{}
	for _, f := range res.Findings {
		by[string(f.Severity)]++
	}
	winStart := res.Window.Start
	winEnd := res.Window.End
	winDur := winEnd.Sub(winStart)
	if winDur <= 0 {
		winDur = time.Second
	}

	alerts := make([]AlertRow, 0, len(res.Stats))
	for _, s := range res.Stats {
		row := AlertRow{
			Name:         s.AlertName,
			Group:        s.Group,
			Episodes:     len(s.Episodes),
			Share:        s.ShareFiring,
			Median:       analyze.HumanDuration(s.MedianDuration),
			Cardinality:  s.DistinctSets,
			PendingNever: s.PendingNever,
			Spark:        s.DailySpark,
			DailyShare:   s.DailyShare,
			Hourly:       s.HourlyHistogram[:],
		}
		if s.Rule != nil {
			row.Expr = s.Rule.Query
			if s.Rule.Duration > 0 {
				row.For = analyze.HumanDuration(time.Duration(s.Rule.Duration * float64(time.Second)))
			}
			row.Health = s.Rule.Health
		}
		for _, ls := range analyze.TopOffenders(s, 5) {
			row.Offenders = append(row.Offenders, Offender{
				Labels:   analyze.FormatLabels(ls.Labels),
				Episodes: len(ls.Episodes),
			})
		}
		for _, e := range s.Episodes {
			row.EpisodeMarks = append(row.EpisodeMarks, Mark{
				Start: float64(e.Start.Sub(winStart)) / float64(winDur),
				End:   float64(e.End.Sub(winStart)) / float64(winDur),
			})
		}
		alerts = append(alerts, row)
	}
	findings := make([]FindingRow, 0, len(res.Findings))
	for _, f := range res.Findings {
		fr := FindingRow{
			ID:        f.ID,
			Kind:      string(f.Kind),
			KindTitle: f.Title,
			Severity:  string(f.Severity),
			Alert:     f.AlertName,
			Title:     f.Title,
			Evidence:  f.Evidence,
			Fix:       f.Fix,
		}
		if f.Recommendation != nil {
			fr.Recommendation = f.Recommendation.Headline
			if fr.Recommendation == "" {
				fr.Recommendation = f.Recommendation.Summary
			}
			fr.Details = f.Recommendation.Details
			fr.Fix = fr.Recommendation
			fr.Honest = f.Recommendation.Honest
			fr.Snippet = f.Recommendation.YAMLSnippet
			fr.DetectionDelay = f.Recommendation.DetectionDelayHuman
			fr.NoiseReduction = formatNoiseRec(f.Recommendation)
		}
		if fr.Alert == "" && f.Labels != nil {
			fr.Alert = f.Labels["metric"]
		}
		findings = append(findings, fr)
	}

	timeline := buildTimeline(res.Stats, winStart, winEnd)

	title := "ALERTHUSH"
	if snap.Source.URL != "" {
		title += " — " + snap.Source.URL
	}
	return Data{
		Title:       title,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		ToolVersion: toolVersion,
		SourceURL:   snap.Source.URL,
		Window: Window{
			Start:        res.Window.Start.Format(time.RFC3339),
			End:          res.Window.End.Format(time.RFC3339),
			StartHuman:   humanTime(res.Window.Start),
			EndHuman:     humanTime(res.Window.End),
			Requested:    analyze.HumanDuration(res.Window.Requested),
			HistoryShort: res.Window.HistoryShort,
			HistoryNote:  res.Window.HistoryNote,
		},
		Notes:      res.Notes,
		ApproxNote: res.ApproxNote,
		Summary:    summaryWithNoise(len(res.Stats), res.TotalEps, len(res.Findings), by, res.Findings),
		Alerts:     alerts,
		Findings:   findings,
		Timeline:   timeline,
	}
}

func formatNoise(before, after int) string {
	if before <= 0 {
		return ""
	}
	if after >= before {
		return "no reduction"
	}
	pct := (before - after) * 100 / before
	return fmt.Sprintf("%d → %d episodes (−%d%%)", before, after, pct)
}

func formatNoiseRec(rec *analyze.Recommendation) string {
	if rec == nil || rec.EpisodesBefore <= 0 {
		return ""
	}
	if rec.SilencesAll && rec.SuggestedKeep == 0 {
		return "not a win"
	}
	return formatNoise(rec.EpisodesBefore, rec.EpisodesAfter)
}

func summaryWithNoise(alerts, episodes, findings int, by map[string]int, fs []analyze.Finding) Summary {
	seen := map[string]bool{}
	avoidable := 0
	for _, f := range fs {
		rec := f.Recommendation
		if rec == nil || (rec.SilencesAll && rec.SuggestedKeep == 0) {
			continue
		}
		if rec.EpisodesBefore <= rec.EpisodesAfter {
			continue
		}
		key := f.AlertName + "\t" + f.Group
		if seen[key] {
			continue
		}
		seen[key] = true
		avoidable += rec.EpisodesBefore - rec.EpisodesAfter
	}
	s := Summary{
		Alerts:            alerts,
		Episodes:          episodes,
		Findings:          findings,
		BySeverity:        by,
		EpisodesAvoidable: avoidable,
	}
	if episodes > 0 && avoidable > 0 {
		s.NoiseReductionShare = float64(avoidable) / float64(episodes)
		s.NoiseReduction = fmt.Sprintf("%d of %d episodes (−%d%%)", avoidable, episodes, avoidable*100/episodes)
	}
	return s
}

func humanTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2 Jan 2006 15:04 UTC")
}

func buildTimeline(stats []analyze.AlertStats, start, end time.Time) []TimelinePt {
	dur := end.Sub(start)
	if dur <= 0 {
		return nil
	}
	buckets := 48
	step := dur / time.Duration(buckets)
	if step < time.Minute {
		step = time.Minute
		buckets = int(dur / step)
		if buckets < 1 {
			buckets = 1
		}
	}
	counts := make([]int, buckets)
	for _, s := range stats {
		for _, e := range s.Episodes {
			for i := 0; i < buckets; i++ {
				bs := start.Add(time.Duration(i) * step)
				be := bs.Add(step)
				if e.Start.Before(be) && e.End.After(bs) {
					counts[i]++
				}
			}
		}
	}
	out := make([]TimelinePt, 0, buckets)
	for i, c := range counts {
		t := start.Add(time.Duration(i) * step)
		out = append(out, TimelinePt{
			T:      t.Format(time.RFC3339),
			THuman: humanTime(t),
			Count:  c,
		})
	}
	return out
}
