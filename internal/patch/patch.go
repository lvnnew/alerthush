package patch

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/lvnnew/alerthush/internal/analyze"
)

// Result is a suggested patch for a local rule file.
type Result struct {
	Path    string
	Alert   string
	Unified string
	Note    string
}

// SuggestForFile attempts to emit a unified diff that adds/updates `for` on an alert in a YAML file.
// Never modifies the file; read-only suggestion. Works best on simple Prometheus rule YAML /
// PrometheusRule manifests with `alert: Name` blocks.
func SuggestForFile(path, alertName string, forDur, keepDur time.Duration) (*Result, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text := string(raw)
	lines := strings.Split(text, "\n")

	alertRe := regexp.MustCompile(`^(\s*(?:-\s+)?)alert:\s*` + regexp.QuoteMeta(alertName) + `\s*$`)
	forRe := regexp.MustCompile(`^(\s*)for:\s*\S+\s*$`)
	keepRe := regexp.MustCompile(`^(\s*)keep_firing_for:\s*\S+\s*$`)

	start := -1
	indent := ""
	for i, line := range lines {
		if m := alertRe.FindStringSubmatch(line); m != nil {
			start = i
			// Indent for inserted keys: list-item content indent.
			prefix := m[1]
			if strings.Contains(prefix, "-") {
				indent = strings.Replace(prefix, "-", " ", 1)
			} else {
				indent = prefix
			}
			break
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("alert %q not found in %s", alertName, path)
	}

	// Find end of this alert rule block (next alert/record at same indent or less).
	end := len(lines)
	blockIndent := len(indent)
	nextAlert := regexp.MustCompile(`^\s{0,` + fmt.Sprint(blockIndent) + `}(alert|record):\s*`)
	for i := start + 1; i < len(lines); i++ {
		if nextAlert.MatchString(lines[i]) && !strings.HasPrefix(lines[i], indent+" ") && !strings.HasPrefix(lines[i], indent+"\t") {
			// same or lower indent key
			trimmed := strings.TrimLeft(lines[i], " \t")
			lead := len(lines[i]) - len(trimmed)
			if lead <= blockIndent {
				end = i
				break
			}
		}
	}

	block := append([]string{}, lines[start:end]...)
	newBlock := rewriteBlock(block, indent, forDur, keepDur, forRe, keepRe)

	var b strings.Builder
	b.WriteString(fmt.Sprintf("--- a/%s\n+++ b/%s\n", path, path))
	b.WriteString(fmt.Sprintf("@@ alert %s @@\n", alertName))
	for _, l := range block {
		b.WriteString("-" + l + "\n")
	}
	for _, l := range newBlock {
		b.WriteString("+" + l + "\n")
	}

	return &Result{
		Path:    path,
		Alert:   alertName,
		Unified: b.String(),
		Note:    "Suggested patch only — alerthush never modifies the Prometheus server or your files unless you apply this yourself.",
	}, nil
}

func rewriteBlock(block []string, indent string, forDur, keepDur time.Duration, forRe, keepRe *regexp.Regexp) []string {
	forStr := formatDur(forDur)
	keepStr := ""
	if keepDur > 0 {
		keepStr = formatDur(keepDur)
	}
	out := make([]string, 0, len(block)+2)
	hasFor, hasKeep := false, false
	for _, line := range block {
		switch {
		case forRe.MatchString(line):
			hasFor = true
			out = append(out, indent+"  for: "+forStr)
		case keepRe.MatchString(line):
			hasKeep = true
			if keepStr != "" {
				out = append(out, indent+"  keep_firing_for: "+keepStr)
			}
		default:
			out = append(out, line)
		}
	}
	// Insert after alert: line
	if !hasFor || (keepStr != "" && !hasKeep) {
		inserted := make([]string, 0, len(out)+2)
		for i, line := range out {
			inserted = append(inserted, line)
			if i == 0 {
				if !hasFor {
					inserted = append(inserted, indent+"  for: "+forStr)
				}
				if keepStr != "" && !hasKeep {
					inserted = append(inserted, indent+"  keep_firing_for: "+keepStr)
				}
			}
		}
		out = inserted
	}
	return out
}

func formatDur(d time.Duration) string {
	if d%time.Hour == 0 && d >= time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

// FromRecommendation builds a patch using analyze recommendation values.
func FromRecommendation(path, alert string, rec *analyze.Recommendation) (*Result, error) {
	if rec == nil || rec.SuggestedFor == 0 {
		return nil, fmt.Errorf("no suggested for duration")
	}
	return SuggestForFile(path, alert, rec.SuggestedFor, rec.SuggestedKeep)
}
