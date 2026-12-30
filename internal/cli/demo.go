package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/output"
	"github.com/lvnnew/alerthush/internal/report"
	"github.com/lvnnew/alerthush/internal/snapshot"
	"github.com/lvnnew/alerthush/internal/version"
)

func newDemoCmd() *cobra.Command {
	var reportPath string
	cmd := &cobra.Command{
		Use:   "demo",
		Short: "Run showcase commands against the in-process demo snapshot",
		Example: `  alerthush demo
  alerthush demo --report report.html
  alerthush report --demo -o report.html`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			snap, err := snapshot.LoadDemo()
			if err != nil {
				return err
			}
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			res := analyze.Analyze(snap, cfg)
			o := outOpts()

			_, _ = fmt.Fprintln(os.Stdout, "\n═══ demo: top ═══")
			output.PrintHeader(o, "top")
			h, rows := output.TopRows(res.Stats, 8, o.ColorEnabled())
			output.PrintTable(o, h, rows)

			_, _ = fmt.Fprintln(os.Stdout, "\n═══ demo: findings ═══")
			if err := renderFindings(o, res.Findings, res); err != nil {
				return err
			}

			_, _ = fmt.Fprintln(os.Stdout, "\n═══ demo: explain AcmeAPIHighLatency ═══")
			printExplain(o, res, "AcmeAPIHighLatency", "")

			if reportPath != "" {
				data := report.Build(snap, res, version.String())
				f, err := os.Create(reportPath)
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
				info, _ := os.Stat(reportPath)
				sz := int64(0)
				if info != nil {
					sz = info.Size()
				}
				_, _ = fmt.Fprintf(os.Stdout, "✓ HTML report written to %s (%s)\n", reportPath, humanBytes(sz))
				return nil
			}
			_, _ = fmt.Fprintln(os.Stdout, "\nNext: alerthush demo --report report.html")
			_, _ = fmt.Fprintln(os.Stdout, "      alerthush report --demo -o report.html")
			return nil
		},
	}
	cmd.Flags().StringVar(&reportPath, "report", "", "write a self-contained HTML report to this path")
	return cmd
}
