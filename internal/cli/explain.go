package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/output"
	"github.com/lvnnew/alerthush/internal/patch"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func newExplainCmd() *cobra.Command {
	var (
		patchFile string
		group     string
	)
	cmd := &cobra.Command{
		Use:   "explain <alert>",
		Short: "Deep-dive one alert: episodes, offenders, recommendations",
		Args:  cobra.ExactArgs(1),
		Example: `  alerthush explain PodCrashLooping -s snap.json
  alerthush explain Dup --demo --group g1
  alerthush explain AcmeAPIHighLatency --demo --patch ./rules/acme.yml`,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			snap, err := loadSnapshot()
			if err != nil {
				return err
			}
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			res := analyze.Analyze(snap, cfg)
			matches := matchAlertStats(res.Stats, name, group)
			if len(matches) == 0 {
				matches = matchAmbiguousGroup(snap, res.Stats, name, group)
			}
			if len(matches) == 0 {
				return fmt.Errorf("alert %q not found in snapshot/rules", name)
			}
			o := outOpts()
			if o.Format == output.FormatJSON {
				if len(matches) == 1 && matches[0].Ambiguous && group == "" && len(matches[0].Groups) > 1 {
					var payload []map[string]any
					for _, g := range matches[0].Groups {
						st := cloneStatsForGroup(snap, matches[0], g)
						payload = append(payload, map[string]any{
							"stats":    st,
							"findings": filterFindings(res.Findings, st.AlertName, st.Group),
						})
					}
					return output.WriteJSON(o.Writer, payload)
				}
				if len(matches) == 1 {
					st := matches[0]
					payload := map[string]any{
						"stats":    st,
						"findings": filterFindings(res.Findings, st.AlertName, st.Group),
					}
					return output.WriteJSON(o.Writer, payload)
				}
				var payload []map[string]any
				for _, st := range matches {
					payload = append(payload, map[string]any{
						"stats":    st,
						"findings": filterFindings(res.Findings, st.AlertName, st.Group),
					})
				}
				return output.WriteJSON(o.Writer, payload)
			}

			if len(matches) > 1 && group == "" {
				_, _ = fmt.Fprintf(os.Stdout, "alert %s exists in %d groups — showing each separately (use --group to select one)\n", name, len(matches))
			}
			if len(matches) == 1 && matches[0].Ambiguous && group == "" && len(matches[0].Groups) > 1 {
				_, _ = fmt.Fprintf(os.Stdout, "alert %s exists in groups %s — series could not be attributed; showing each group separately (use --group to select one)\n",
					name, strings.Join(matches[0].Groups, ", "))
				for i, g := range matches[0].Groups {
					if i > 0 {
						_, _ = fmt.Fprintln(os.Stdout)
					}
					view := cloneStatsForGroup(snap, matches[0], g)
					printExplainStats(o, res, view)
				}
				return maybeFailOn(filterFindings(res.Findings, name, ""))
			}
			var allFindings []analyze.Finding
			for i, st := range matches {
				if i > 0 {
					_, _ = fmt.Fprintln(os.Stdout)
				}
				printExplainStats(o, res, st)
				fs := filterFindings(res.Findings, st.AlertName, st.Group)
				allFindings = append(allFindings, fs...)
				rec := analyze.SuggestFor(*st, cfg)
				if patchFile != "" && rec != nil {
					popts := patch.Options{Group: st.Group}
					if st.Rule != nil {
						popts.Expr = st.Rule.Query
						popts.Labels = st.Rule.Labels
					}
					p, err := patch.FromRecommendationFull(patchFile, st.AlertName, rec, popts)
					if err != nil {
						return err
					}
					_, _ = fmt.Fprintln(os.Stdout, "\nSuggested patch (not applied):")
					_, _ = fmt.Fprintln(os.Stdout, p.Unified)
					output.PrintMuted(o, p.Note)
				}
			}
			return maybeFailOn(allFindings)
		},
	}
	cmd.Flags().StringVar(&patchFile, "patch", "", "emit a unified diff against a local rules YAML / PrometheusRule file")
	cmd.Flags().StringVar(&group, "group", "", "rule group when the same alert name exists in multiple groups")
	return cmd
}

func matchAmbiguousGroup(snap *snapshot.Snapshot, stats []analyze.AlertStats, name, group string) []*analyze.AlertStats {
	if group == "" {
		return nil
	}
	for i := range stats {
		if !strings.EqualFold(stats[i].AlertName, name) || !stats[i].Ambiguous {
			continue
		}
		for _, g := range stats[i].Groups {
			if g == group {
				return []*analyze.AlertStats{cloneStatsForGroup(snap, &stats[i], group)}
			}
		}
	}
	return nil
}

func cloneStatsForGroup(snap *snapshot.Snapshot, st *analyze.AlertStats, group string) *analyze.AlertStats {
	cp := *st
	cp.Group = group
	cp.Rule = nil
	if snap != nil {
		for _, rg := range snap.Rules {
			if rg.Name != group {
				continue
			}
			for i := range rg.Rules {
				if rg.Rules[i].Name == st.AlertName {
					r := rg.Rules[i]
					cp.Rule = &r
					break
				}
			}
		}
	}
	return &cp
}

func matchAlertStats(stats []analyze.AlertStats, name, group string) []*analyze.AlertStats {
	var out []*analyze.AlertStats
	for i := range stats {
		if !strings.EqualFold(stats[i].AlertName, name) {
			continue
		}
		if group != "" && stats[i].Group != group {
			continue
		}
		out = append(out, &stats[i])
	}
	return out
}

func printExplain(o output.Options, res *analyze.Result, name, group string) {
	matches := matchAlertStats(res.Stats, name, group)
	for i, st := range matches {
		if i > 0 {
			_, _ = fmt.Fprintln(os.Stdout)
		}
		printExplainStats(o, res, st)
	}
}

func printExplainStats(o output.Options, res *analyze.Result, st *analyze.AlertStats) {
	title := "explain " + st.AlertName
	if st.Group != "" {
		title += " (" + st.Group + ")"
	}
	output.PrintHeader(o, title)
	_, _ = fmt.Fprintf(os.Stdout, "episodes=%d  firing=%.0f%%  median=%s  p75=%s  label_sets=%d  pending never fired=%d\n",
		len(st.Episodes), st.ShareFiring*100, analyze.HumanDuration(st.MedianDuration), analyze.HumanDuration(st.P75Duration), st.DistinctSets, st.PendingNever)
	if st.MedianGap > 0 {
		_, _ = fmt.Fprintf(os.Stdout, "median gap within a series=%s\n", analyze.HumanDuration(st.MedianGap))
	}
	if len(st.DailySpark) > 0 {
		_, _ = fmt.Fprintf(os.Stdout, "spark  %s\n", output.Sparkline(st.DailySpark, min(28, len(st.DailySpark))))
	}
	if st.Rule != nil {
		_, _ = fmt.Fprintf(os.Stdout, "rule group %s · for %s · health %s\n",
			st.Group, formatSec(st.Rule.Duration), st.Rule.Health)
		_, _ = fmt.Fprintf(os.Stdout, "expr   %s\n", output.Truncate(st.Rule.Query, output.TermWidth()-8))
	} else if st.Group != "" {
		_, _ = fmt.Fprintf(os.Stdout, "rule group %s\n", st.Group)
	}

	_, _ = fmt.Fprintln(os.Stdout, "\nTop offending label sets:")
	off := analyze.TopOffenders(*st, 5)
	if len(off) == 0 {
		_, _ = fmt.Fprintln(os.Stdout, "  (none)")
	}
	for _, ls := range off {
		_, _ = fmt.Fprintf(os.Stdout, "  %3d  %s\n", len(ls.Episodes), analyze.FormatLabels(ls.Labels))
	}

	_, _ = fmt.Fprintln(os.Stdout, "\nTime-of-day (UTC, relative):")
	_, _ = fmt.Fprintln(os.Stdout, "  "+hourSpark(st.HourlyHistogram[:]))

	fs := filterFindings(res.Findings, st.AlertName, st.Group)
	if len(fs) > 0 {
		_, _ = fmt.Fprintln(os.Stdout, "\nFindings:")
		for _, f := range fs {
			badge := output.SeverityBadge(f.Severity, o.ColorEnabled())
			_, _ = fmt.Fprintf(os.Stdout, "  %s %s — %s\n", badge, f.Kind, f.Evidence)
			if f.Recommendation != nil {
				line := f.Recommendation.Headline
				if line == "" {
					line = f.Recommendation.Summary
				}
				_, _ = fmt.Fprintf(os.Stdout, "         → %s\n", line)
				if f.Recommendation.Details != "" {
					output.PrintMuted(o, "         "+f.Recommendation.Details)
				}
				output.PrintMuted(o, "         "+f.Recommendation.Honest)
				if f.Recommendation.YAMLSnippet != "" {
					_, _ = fmt.Fprintf(os.Stdout, "         yaml:\n%s\n", indent(f.Recommendation.YAMLSnippet, "           "))
				}
			} else if f.Fix != "" {
				_, _ = fmt.Fprintf(os.Stdout, "         → %s\n", f.Fix)
			}
		}
	}
}

func filterFindings(all []analyze.Finding, alert, group string) []analyze.Finding {
	var out []analyze.Finding
	for _, f := range all {
		matchAlert := strings.EqualFold(f.AlertName, alert)
		matchOther := findingMentionsAlert(f, alert)
		if !matchAlert && !matchOther {
			continue
		}
		// When explaining a concrete group, never mix findings from another group.
		if group != "" && f.Group != "" && f.Group != group {
			continue
		}
		out = append(out, f)
	}
	return out
}

// findingMentionsAlert is true when a co_firing (or similar) finding references alert
// via labels.other / labels.cluster without being primarily about that alert.
func findingMentionsAlert(f analyze.Finding, alert string) bool {
	if f.Labels == nil {
		return false
	}
	if strings.EqualFold(f.Labels["other"], alert) {
		return true
	}
	if cluster := f.Labels["cluster"]; cluster != "" {
		for _, part := range strings.Split(cluster, ",") {
			if strings.EqualFold(strings.TrimSpace(part), alert) {
				return true
			}
		}
	}
	return false
}

func formatSec(sec float64) string {
	if sec <= 0 {
		return "0s"
	}
	return time.Duration(sec * float64(time.Second)).String()
}

func hourSpark(hist []float64) string {
	var max float64
	vals := make([]float64, 24)
	for i := 0; i < 24 && i < len(hist); i++ {
		vals[i] = hist[i]
		if hist[i] > max {
			max = hist[i]
		}
	}
	if max > 0 {
		for i := range vals {
			vals[i] /= max
		}
	}
	return output.Sparkline(vals, 24) + "  (hours 0–23 UTC)"
}

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
