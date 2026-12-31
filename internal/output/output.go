package output

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/lvnnew/alerthush/internal/analyze"
)

// Format selects serialization.
type Format string

const (
	FormatAuto     Format = "auto"
	FormatTable    Format = "table"
	FormatCompact  Format = "compact"
	FormatJSON     Format = "json"
	FormatCSV      Format = "csv"
	FormatMarkdown Format = "markdown"
)

// Options control rendering.
type Options struct {
	Format  Format
	NoColor bool
	Wide    bool
	Writer  io.Writer
}

func (o Options) writer() io.Writer {
	if o.Writer != nil {
		return o.Writer
	}
	return os.Stdout
}

// ColorEnabled reports whether ANSI styling should apply.
func (o Options) ColorEnabled() bool {
	if o.NoColor || os.Getenv("NO_COLOR") != "" {
		return false
	}
	return term.IsTerminal(int(os.Stdout.Fd()))
}

// TermWidth returns terminal width or 100.
func TermWidth() int {
	w, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w < 40 {
		return 100
	}
	return w
}

var (
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	mutedStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	accentStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("36"))
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
)

// SeverityBadge returns a styled severity pill.
func SeverityBadge(sev analyze.Severity, color bool) string {
	text := strings.ToUpper(string(sev))
	if !color {
		return text
	}
	switch sev {
	case analyze.SeverityCritical:
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("255")).Background(lipgloss.Color("196")).Render(" " + text + " ")
	case analyze.SeverityHigh:
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("255")).Background(lipgloss.Color("208")).Render(" " + text + " ")
	case analyze.SeverityMedium:
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("228")).Render(" " + text + " ")
	case analyze.SeverityLow:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("33")).Render(" " + text + " ")
	default:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("252")).Background(lipgloss.Color("240")).Render(" " + text + " ")
	}
}

func sparkBars() []rune {
	if os.Getenv("ALERTHUSH_ASCII") != "" {
		return []rune(".:-=+*#%@")
	}
	return []rune("▁▂▃▄▅▆▇█")
}

// Sparkline renders values as a unicode sparkline.
// Values above 1 are treated as counts and scaled to the series maximum.
func Sparkline(values []float64, width int) string {
	if len(values) == 0 {
		return ""
	}
	bars := sparkBars()
	if width <= 0 {
		width = len(values)
	}
	sampled := values
	if len(values) > width {
		sampled = make([]float64, width)
		for i := 0; i < width; i++ {
			idx := int(float64(i) * float64(len(values)-1) / float64(math.Max(float64(width-1), 1)))
			sampled[i] = values[idx]
		}
	}
	max := 0.0
	for _, v := range sampled {
		if v > max {
			max = v
		}
	}
	scale := 1.0
	if max > 1 {
		scale = max
	}
	var b strings.Builder
	for _, v := range sampled {
		if v < 0 {
			v = 0
		}
		v /= scale
		if v > 1 {
			v = 1
		}
		idx := int(math.Round(v * float64(len(bars)-1)))
		b.WriteRune(bars[idx])
	}
	return b.String()
}

// WriteJSON encodes v with indentation.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// WriteCSV writes header + rows.
func WriteCSV(w io.Writer, header []string, rows [][]string) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, row := range rows {
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteMarkdownTable renders a GFM table.
func WriteMarkdownTable(w io.Writer, header []string, rows [][]string) error {
	if _, err := fmt.Fprintln(w, "| "+strings.Join(header, " | ")+" |"); err != nil {
		return err
	}
	sep := make([]string, len(header))
	for i := range sep {
		sep[i] = "---"
	}
	if _, err := fmt.Fprintln(w, "| "+strings.Join(sep, " | ")+" |"); err != nil {
		return err
	}
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, c := range row {
			cells[i] = strings.ReplaceAll(c, "|", "\\|")
		}
		if _, err := fmt.Fprintln(w, "| "+strings.Join(cells, " | ")+" |"); err != nil {
			return err
		}
	}
	return nil
}

// PrintHeader prints a branded section header.
func PrintHeader(o Options, title string) {
	w := o.writer()
	line := "alerthush · " + title
	if o.ColorEnabled() {
		line = accentStyle.Render(line)
	}
	_, _ = fmt.Fprintln(w, line)
}

// PrintNote prints a muted/warning note.
func PrintNote(o Options, msg string) {
	w := o.writer()
	if o.ColorEnabled() {
		msg = warnStyle.Render("⚠ " + msg)
	} else {
		msg = "NOTE: " + msg
	}
	_, _ = fmt.Fprintln(w, msg)
}

// PrintMuted prints muted text.
func PrintMuted(o Options, msg string) {
	w := o.writer()
	if o.ColorEnabled() {
		msg = mutedStyle.Render(msg)
	}
	_, _ = fmt.Fprintln(w, msg)
}

// Truncate shortens s to max runes.
func Truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + "…"
}

// PrintTable prints a simple aligned table.
func PrintTable(o Options, header []string, rows [][]string) {
	w := o.writer()
	color := o.ColorEnabled()
	widths := columnWidths(header, rows)
	tw := TermWidth()
	widths = fitWidths(widths, tw)

	hdr := renderRow(header, widths)
	if color {
		hdr = headerStyle.Render(hdr)
	}
	_, _ = fmt.Fprintln(w, hdr)
	for _, row := range rows {
		cells := make([]string, len(header))
		for i := range header {
			if i < len(row) {
				cells[i] = Truncate(row[i], widths[i])
			}
		}
		_, _ = fmt.Fprintln(w, renderRow(cells, widths))
	}
}

func columnWidths(header []string, rows [][]string) []int {
	w := make([]int, len(header))
	for i, h := range header {
		w[i] = utf8.RuneCountInString(h)
	}
	for _, row := range rows {
		for i, c := range row {
			if i >= len(w) {
				continue
			}
			n := utf8.RuneCountInString(c)
			if n > w[i] {
				w[i] = n
			}
		}
	}
	return w
}

func fitWidths(widths []int, termWidth int) []int {
	gap := 2 * (len(widths) - 1)
	total := gap
	for _, w := range widths {
		total += w
	}
	if total <= termWidth || len(widths) == 0 {
		return widths
	}
	// Shrink the last column first, then others from the end.
	overflow := total - termWidth
	out := append([]int{}, widths...)
	for i := len(out) - 1; i >= 0 && overflow > 0; i-- {
		minW := 6
		if i == 0 {
			minW = 8
		}
		can := out[i] - minW
		if can <= 0 {
			continue
		}
		if can > overflow {
			out[i] -= overflow
			overflow = 0
		} else {
			out[i] -= can
			overflow -= can
		}
	}
	return out
}

func renderRow(cells []string, widths []int) string {
	parts := make([]string, len(widths))
	for i := range widths {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		parts[i] = padRight(cell, widths[i])
	}
	return strings.Join(parts, "  ")
}

func padRight(s string, width int) string {
	n := utf8.RuneCountInString(s)
	if n >= width {
		return s
	}
	return s + strings.Repeat(" ", width-n)
}

// FindingsRows builds table rows for findings.
func FindingsRows(findings []analyze.Finding, color bool) (header []string, rows [][]string) {
	header = []string{"SEV", "FINDING", "ALERT", "EVIDENCE", "FIX"}
	for _, f := range findings {
		sev := string(f.Severity)
		if color {
			sev = SeverityBadge(f.Severity, true)
		} else {
			sev = strings.ToUpper(sev)
		}
		fix := f.Fix
		if f.Recommendation != nil {
			if f.Recommendation.Headline != "" {
				fix = f.Recommendation.Headline
			} else if f.Recommendation.Summary != "" {
				fix = f.Recommendation.Summary
			}
		}
		alert := f.AlertName
		if alert == "" {
			alert = f.Labels["metric"]
		}
		title := f.Title
		if title == "" {
			title = analyze.KindTitle(f.Kind)
		}
		rows = append(rows, []string{sev, title, alert, f.Evidence, fix})
	}
	return header, rows
}

// TopRows builds rows for top alerts by episode count.
func TopRows(stats []analyze.AlertStats, limit int, color bool) (header []string, rows [][]string) {
	header = []string{"ALERT", "EPISODES", "FIRING%", "MEDIAN", "CARD", "SPARK"}
	n := limit
	if n <= 0 || n > len(stats) {
		n = len(stats)
	}
	sparkW := 14
	for i := 0; i < n; i++ {
		s := stats[i]
		if len(s.Episodes) == 0 && s.ShareFiring == 0 {
			continue
		}
		spark := Sparkline(s.DailySpark, sparkW)
		rows = append(rows, []string{
			s.AlertName,
			fmt.Sprintf("%d", len(s.Episodes)),
			fmt.Sprintf("%.0f%%", s.ShareFiring*100),
			formatShortDur(s.MedianDuration),
			fmt.Sprintf("%d", s.DistinctSets),
			spark,
		})
	}
	return header, rows
}

func formatShortDur(d time.Duration) string {
	if d <= 0 {
		return "-"
	}
	return analyze.HumanDuration(d)
}
