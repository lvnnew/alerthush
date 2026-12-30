package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/output"
)

func newFindingsCmd() *cobra.Command {
	var kind string
	cmd := &cobra.Command{
		Use:   "findings",
		Short: "List alert hygiene findings with evidence and fixes",
		Example: `  alerthush findings --snapshot snap.json
  alerthush findings -s snap.json --fail-on high
  alerthush findings -s snap.json --kind flapping --format json`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			snap, err := loadSnapshot()
			if err != nil {
				return err
			}
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			res := analyze.Analyze(snap, cfg)
			findings := res.Findings
			if kind != "" {
				var filtered []analyze.Finding
				for _, f := range findings {
					if strings.EqualFold(string(f.Kind), kind) {
						filtered = append(filtered, f)
					}
				}
				findings = filtered
			}
			o := outOpts()
			if err := renderFindings(o, findings, res); err != nil {
				return err
			}
			return maybeFailOn(findings)
		},
	}
	cmd.Flags().StringVar(&kind, "kind", "", "filter by kind (flapping|always_firing|noisy|…)")
	return cmd
}

func renderFindings(o output.Options, findings []analyze.Finding, res *analyze.Result) error {
	switch o.Format {
	case output.FormatJSON:
		return output.WriteJSON(o.Writer, findings)
	case output.FormatCSV:
		h, rows := plainFindingRows(findings)
		return output.WriteCSV(o.Writer, h, rows)
	case output.FormatMarkdown:
		h, rows := plainFindingRows(findings)
		return output.WriteMarkdownTable(o.Writer, h, rows)
	default:
		output.PrintHeader(o, "findings")
		if res.Window.HistoryShort && res.Window.HistoryNote != "" {
			output.PrintNote(o, res.Window.HistoryNote)
		}
		output.PrintMuted(o, fmt.Sprintf("findings=%d episodes=%d | %s", len(findings), res.TotalEps, res.ApproxNote))
		if len(findings) == 0 {
			_, _ = fmt.Fprintln(os.Stdout, "No findings. Your alerts look quiet — or history is empty.")
			return nil
		}
		h, rows := output.FindingsRows(findings, o.ColorEnabled())
		if !o.Wide {
			for i := range rows {
				if len(rows[i]) > 3 {
					rows[i][3] = output.Truncate(rows[i][3], 48)
				}
				if len(rows[i]) > 4 {
					rows[i][4] = output.Truncate(rows[i][4], 42)
				}
			}
		}
		output.PrintTable(o, h, rows)
		return nil
	}
}

func plainFindingRows(findings []analyze.Finding) ([]string, [][]string) {
	h := []string{"severity", "finding", "alert", "evidence", "fix"}
	var rows [][]string
	for _, f := range findings {
		fix := f.Fix
		if f.Recommendation != nil && f.Recommendation.Summary != "" {
			fix = f.Recommendation.Summary
		}
		alert := f.AlertName
		if alert == "" {
			alert = f.Labels["metric"]
		}
		title := f.Title
		if title == "" {
			title = analyze.KindTitle(f.Kind)
		}
		rows = append(rows, []string{string(f.Severity), title, alert, f.Evidence, fix})
	}
	return h, rows
}
