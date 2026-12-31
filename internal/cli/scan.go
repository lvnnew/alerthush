package cli

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/lvnnew/alerthush/internal/output"
	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func newScanCmd() *cobra.Command {
	var (
		window          string
		step            string
		out             string
		rulesURL        string
		gentle          time.Duration
		skipMetricCheck bool
	)
	cmd := &cobra.Command{
		Use:   "scan",
		Short: "Collect ALERTS history + rules into a JSON snapshot (read-only)",
		Example: `  alerthush scan --url http://localhost:9090 --window 14d -o snap.json
  alerthush scan --url http://victoriametrics:8428 --rules-url http://vmalert:8880 --window 7d -o snap.json
  ALERTHUSH_BEARER_TOKEN=… alerthush scan --url https://prom.example -o snap.json`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			url := resolveURL()
			if url == "" {
				return fmt.Errorf("--url is required (or set ALERTHUSH_URL)")
			}
			win, err := parseWindow(window)
			if err != nil {
				return fmt.Errorf("window: %w", err)
			}
			var stepDur time.Duration
			if step != "" {
				stepDur, err = time.ParseDuration(step)
				if err != nil {
					return fmt.Errorf("step: %w", err)
				}
			}
			if out == "" {
				out = "alerthush-snapshot.json"
			}
			o := outOpts()
			output.PrintHeader(o, "scan")
			msg := fmt.Sprintf("url=%s window=%s", prom.RedactURL(url), win)
			if rulesURL != "" {
				msg += fmt.Sprintf(" rules-url=%s", prom.RedactURL(rulesURL))
			}
			output.PrintMuted(o, msg)

			snap, err := snapshot.Scan(cmd.Context(), snapshot.ScanOptions{
				URL:             url,
				RulesURL:        rulesURL,
				Window:          win,
				Step:            stepDur,
				Auth:            prom.FromEnv(),
				Gentle:          gentle,
				SkipMetricCheck: skipMetricCheck,
			})
			if err != nil {
				return err
			}
			if err := snap.Save(out); err != nil {
				return err
			}
			nRules := 0
			for _, g := range snap.Rules {
				for _, r := range g.Rules {
					if r.Type != "recording" {
						nRules++
					}
				}
			}
			_, _ = fmt.Fprintf(os.Stdout, "wrote %s  rules=%d series=%d samples≈%d\n",
				out, nRules, len(snap.Series), countSamples(snap))
			if nRules == 0 {
				output.PrintNote(o, "No alerting rules in snapshot. For VictoriaMetrics use --rules-url pointing at vmalert.")
			}
			if snap.Window.HistoryShort && snap.Window.HistoryNote != "" {
				output.PrintNote(o, snap.Window.HistoryNote)
			}
			for _, n := range snap.Notes {
				output.PrintNote(o, n)
			}
			for _, w := range snap.Warnings {
				output.PrintNote(o, w)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&window, "window", "14d", "history window (e.g. 14d, 7d, 48h)")
	cmd.Flags().StringVar(&step, "step", "", "range-query step (default: adaptive)")
	cmd.Flags().StringVarP(&out, "output", "o", "", "snapshot output path (default alerthush-snapshot.json)")
	cmd.Flags().StringVar(&rulesURL, "rules-url", "", "alternate /api/v1/rules base URL (vmalert / ruler); required for VictoriaMetrics")
	cmd.Flags().DurationVar(&gentle, "gentle", 50*time.Millisecond, "pause between range-query chunks")
	cmd.Flags().BoolVar(&skipMetricCheck, "skip-metric-check", false, "do not probe whether rule metrics exist")
	return cmd
}

func countSamples(snap *snapshot.Snapshot) int {
	n := 0
	for _, s := range snap.Series {
		n += len(s.Values)
	}
	return n
}
