package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/output"
	"github.com/lvnnew/alerthush/internal/report"
	"github.com/lvnnew/alerthush/internal/version"
)

func newReportCmd() *cobra.Command {
	var htmlOut string
	cmd := &cobra.Command{
		Use:   "report",
		Short: "Summary report; optional self-contained HTML dashboard",
		Example: `  alerthush report --snapshot snap.json
  alerthush report -s snap.json -o report.html
  alerthush report -s snap.json --html report.html --fail-on high`,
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
			o := outOpts()

			if htmlOut != "" {
				data := report.Build(snap, res, version.String())
				f, err := os.Create(htmlOut)
				if err != nil {
					return err
				}
				if err := report.WriteHTML(f, data); err != nil {
					_ = f.Close()
					return err
				}
				if err := f.Close(); err != nil {
					return err
				}
				info, _ := os.Stat(htmlOut)
				sz := int64(0)
				if info != nil {
					sz = info.Size()
				}
				_, _ = fmt.Fprintf(os.Stdout, "✓ HTML report written to %s (%s)\n", htmlOut, humanBytes(sz))
				return maybeFailOn(res.Findings)
			}

			if o.Format == output.FormatJSON {
				return output.WriteJSON(o.Writer, res)
			}

			output.PrintHeader(o, "report")
			if res.Window.HistoryShort && res.Window.HistoryNote != "" {
				output.PrintNote(o, res.Window.HistoryNote)
			}
			by := map[analyze.Severity]int{}
			for _, f := range res.Findings {
				by[f.Severity]++
			}
			output.PrintMuted(o, fmt.Sprintf(
				"alerts=%d episodes=%d | critical=%d high=%d medium=%d low=%d info=%d",
				len(res.Stats), res.TotalEps,
				by[analyze.SeverityCritical], by[analyze.SeverityHigh], by[analyze.SeverityMedium],
				by[analyze.SeverityLow], by[analyze.SeverityInfo],
			))

			h, rows := output.TopRows(res.Stats, 10, o.ColorEnabled())
			if len(rows) > 0 {
				_, _ = fmt.Fprintln(os.Stdout, "\nTop alerts")
				output.PrintTable(o, h, rows)
			}
			fh, frows := output.FindingsRows(res.Findings, o.ColorEnabled())
			if len(frows) > 0 {
				_, _ = fmt.Fprintln(os.Stdout, "\nFindings")
				if !o.Wide {
					for i := range frows {
						if len(frows[i]) > 3 {
							frows[i][3] = output.Truncate(frows[i][3], 44)
						}
						if len(frows[i]) > 4 {
							frows[i][4] = output.Truncate(frows[i][4], 40)
						}
					}
				}
				output.PrintTable(o, fh, frows)
			}
			output.PrintMuted(o, res.ApproxNote)
			return maybeFailOn(res.Findings)
		},
	}
	cmd.Flags().StringVarP(&htmlOut, "html", "o", "", "write self-contained HTML report to this path")
	return cmd
}

func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%dB", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1fKiB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1fMiB", float64(n)/(1024*1024))
}
