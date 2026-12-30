package report

import (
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
}

type Window struct {
	Start        string `json:"start"`
	End          string `json:"end"`
	Requested    string `json:"requested"`
	HistoryShort bool   `json:"history_short"`
	HistoryNote  string `json:"history_note"`
}

type Summary struct {
	Alerts     int            `json:"alerts"`
	Episodes   int            `json:"episodes"`
	Findings   int            `json:"findings"`
	BySeverity map[string]int `json:"by_severity"`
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
	Hourly       []float64  `json:"hourly"`
	Expr         string     `json:"expr,omitempty"`
	For          string     `json:"for,omitempty"`
	Health       string     `json:"health,omitempty"`
	Offenders    []Offender `json:"offenders,omitempty"`
}

type Offender struct {
	Labels   string `json:"labels"`
	Episodes int    `json:"episodes"`
}

type FindingRow struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Alert    string `json:"alert"`
	Title    string `json:"title"`
	Evidence string `json:"evidence"`
	Fix      string `json:"fix"`
	Honest   string `json:"honest,omitempty"`
	Snippet  string `json:"snippet,omitempty"`
}

// Build constructs report data from analysis.
func Build(snap *snapshot.Snapshot, res *analyze.Result, toolVersion string) Data {
	by := map[string]int{}
	for _, f := range res.Findings {
		by[string(f.Severity)]++
	}
	alerts := make([]AlertRow, 0, len(res.Stats))
	for _, s := range res.Stats {
		row := AlertRow{
			Name:         s.AlertName,
			Group:        s.Group,
			Episodes:     len(s.Episodes),
			Share:        s.ShareFiring,
			Median:       s.MedianDuration.String(),
			Cardinality:  s.DistinctSets,
			PendingNever: s.PendingNever,
			Spark:        s.DailySpark,
			Hourly:       s.HourlyHistogram[:],
		}
		if s.Rule != nil {
			row.Expr = s.Rule.Query
			if s.Rule.Duration > 0 {
				row.For = time.Duration(s.Rule.Duration * float64(time.Second)).String()
			}
			row.Health = s.Rule.Health
		}
		for _, ls := range analyze.TopOffenders(s, 5) {
			row.Offenders = append(row.Offenders, Offender{
				Labels:   analyze.FormatLabels(ls.Labels),
				Episodes: len(ls.Episodes),
			})
		}
		alerts = append(alerts, row)
	}
	findings := make([]FindingRow, 0, len(res.Findings))
	for _, f := range res.Findings {
		fr := FindingRow{
			ID:       f.ID,
			Kind:     string(f.Kind),
			Severity: string(f.Severity),
			Alert:    f.AlertName,
			Title:    f.Title,
			Evidence: f.Evidence,
			Fix:      f.Fix,
		}
		if f.Recommendation != nil {
			fr.Fix = f.Recommendation.Summary
			fr.Honest = f.Recommendation.Honest
			fr.Snippet = f.Recommendation.YAMLSnippet
		}
		if fr.Alert == "" && f.Labels != nil {
			fr.Alert = f.Labels["metric"]
		}
		findings = append(findings, fr)
	}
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
			Requested:    res.Window.Requested.String(),
			HistoryShort: res.Window.HistoryShort,
			HistoryNote:  res.Window.HistoryNote,
		},
		Notes:      res.Notes,
		ApproxNote: res.ApproxNote,
		Summary: Summary{
			Alerts:     len(res.Stats),
			Episodes:   res.TotalEps,
			Findings:   len(res.Findings),
			BySeverity: by,
		},
		Alerts:   alerts,
		Findings: findings,
	}
}
