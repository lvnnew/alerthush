package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/output"
)

func newTopCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "top",
		Short: "Show noisiest alerts by firing episode count",
		Example: `  alerthush top --snapshot snap.json
  alerthush top -s snap.json --limit 20 --format markdown`,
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
			stats := res.Stats
			switch o.Format {
			case output.FormatJSON:
				n := limit
				if n <= 0 || n > len(stats) {
					n = len(stats)
				}
				if err := output.WriteJSON(o.Writer, stats[:n]); err != nil {
					return err
				}
			case output.FormatCSV, output.FormatMarkdown:
				h, rows := output.TopRows(stats, limit, false)
				if o.Format == output.FormatCSV {
					if err := output.WriteCSV(o.Writer, h, rows); err != nil {
						return err
					}
				} else if err := output.WriteMarkdownTable(o.Writer, h, rows); err != nil {
					return err
				}
			default:
				output.PrintHeader(o, "top")
				if res.Window.HistoryShort && res.Window.HistoryNote != "" {
					output.PrintNote(o, res.Window.HistoryNote)
				}
				h, rows := output.TopRows(stats, limit, o.ColorEnabled())
				if len(rows) == 0 {
					_, _ = fmt.Fprintln(os.Stdout, "No firing episodes in window.")
				} else {
					output.PrintTable(o, h, rows)
				}
			}
			return maybeFailOn(res.Findings)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 15, "max alerts to show")
	return cmd
}
