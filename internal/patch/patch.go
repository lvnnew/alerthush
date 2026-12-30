package patch

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/lvnnew/alerthush/internal/analyze"
)

// Result is a suggested patch for a local rule file.
type Result struct {
	Path    string `json:"path"`
	Alert   string `json:"alert"`
	Group   string `json:"group,omitempty"`
	Unified string `json:"unified"`
	Note    string `json:"note"`
}

// Options controls patch targeting.
type Options struct {
	Group string // optional rule group name
}

// SuggestForFile emits a unified diff that adds/updates `for` / `keep_firing_for`
// on an alert in a Prometheus rules YAML or PrometheusRule manifest.
func SuggestForFile(path, alertName string, forDur, keepDur time.Duration) (*Result, error) {
	return SuggestForFileOpts(path, alertName, forDur, keepDur, Options{})
}

// SuggestForFileOpts is SuggestForFile with group matching.
func SuggestForFileOpts(path, alertName string, forDur, keepDur time.Duration, opts Options) (*Result, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	updated, err := applyInPlace(raw, alertName, opts.Group, forDur, keepDur)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(raw, updated) {
		return nil, fmt.Errorf("no changes for alert %q", alertName)
	}
	if err := validateYAML(updated); err != nil {
		return nil, fmt.Errorf("patched YAML invalid: %w", err)
	}
	return &Result{
		Path:    path,
		Alert:   alertName,
		Group:   opts.Group,
		Unified: unifiedDiff(path, string(raw), string(updated)),
		Note:    "Suggested patch only — alerthush never modifies the Prometheus server or your files unless you apply this yourself (`git apply`).",
	}, nil
}

type targetRule struct {
	alertLine       int    // 1-based line of `alert:` key
	forLine         int    // 1-based line of `for:` value, or 0
	forCol          int    // 1-based column of `for` value start
	keepLine        int
	keepCol         int
	indent          string // indent of keys inside the rule
	insertAfterLine int    // line after which to insert missing keys
	flow            bool   // flow-style mapping `{alert: X, expr: Y}`
}

func applyInPlace(raw []byte, alertName, group string, forDur, keepDur time.Duration) ([]byte, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var docs []*yaml.Node
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse YAML: %w", err)
		}
		docs = append(docs, &doc)
	}
	if len(docs) == 0 {
		return nil, fmt.Errorf("empty YAML")
	}

	var tgt *targetRule
	for _, doc := range docs {
		root := doc
		if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
			root = doc.Content[0]
		}
		if t := findTarget(root, alertName, group); t != nil {
			tgt = t
			break
		}
	}
	if tgt == nil {
		return nil, fmt.Errorf("alert %q not found", alertName)
	}

	lines := splitLinesKeep(string(raw))
	out := append([]string(nil), lines...)

	if tgt.flow && (forDur > 0 && tgt.forLine == 0 || keepDur > 0 && tgt.keepLine == 0) {
		idx := tgt.alertLine - 1
		if idx >= 0 && idx < len(out) {
			line := out[idx]
			var add []string
			if forDur > 0 && tgt.forLine == 0 {
				add = append(add, "for: "+formatDur(forDur))
			}
			if keepDur > 0 && tgt.keepLine == 0 {
				add = append(add, "keep_firing_for: "+formatDur(keepDur))
			}
			out[idx] = injectFlowKeys(line, add)
			// Still update existing keys if present on other lines (unlikely in pure flow).
			if forDur > 0 && tgt.forLine > 0 {
				out[tgt.forLine-1] = replaceScalarValue(out[tgt.forLine-1], tgt.forCol, formatDur(forDur))
			}
			if keepDur > 0 && tgt.keepLine > 0 {
				out[tgt.keepLine-1] = replaceScalarValue(out[tgt.keepLine-1], tgt.keepCol, formatDur(keepDur))
			}
			goto rebuild
		}
	}

	if forDur > 0 {
		val := formatDur(forDur)
		if tgt.forLine > 0 {
			out[tgt.forLine-1] = replaceScalarValue(out[tgt.forLine-1], tgt.forCol, val)
		} else {
			ins := tgt.indent + "for: " + val
			out = insertLine(out, tgt.insertAfterLine, ins)
			if tgt.keepLine > tgt.insertAfterLine {
				tgt.keepLine++
			}
			tgt.insertAfterLine++
		}
	}
	if keepDur > 0 {
		val := formatDur(keepDur)
		if tgt.keepLine > 0 {
			out[tgt.keepLine-1] = replaceScalarValue(out[tgt.keepLine-1], tgt.keepCol, val)
		} else {
			ins := tgt.indent + "keep_firing_for: " + val
			out = insertLine(out, tgt.insertAfterLine, ins)
		}
	}
rebuild:

	var b strings.Builder
	for i, ln := range out {
		b.WriteString(ln)
		if i < len(out)-1 || strings.HasSuffix(string(raw), "\n") {
			b.WriteByte('\n')
		}
	}
	// Always end with newline for YAML friendliness if original had content.
	res := b.String()
	if !strings.HasSuffix(res, "\n") {
		res += "\n"
	}
	return []byte(res), nil
}

func findTarget(root *yaml.Node, alertName, group string) *targetRule {
	if root == nil || root.Kind != yaml.MappingNode {
		return nil
	}
	if spec := mapKey(root, "spec"); spec != nil {
		if t := findInGroups(mapKey(spec, "groups"), alertName, group); t != nil {
			return t
		}
	}
	return findInGroups(mapKey(root, "groups"), alertName, group)
}

func findInGroups(groups *yaml.Node, alertName, group string) *targetRule {
	if groups == nil || groups.Kind != yaml.SequenceNode {
		return nil
	}
	for _, g := range groups.Content {
		if g.Kind != yaml.MappingNode {
			continue
		}
		gname := scalarValue(mapKey(g, "name"))
		if group != "" && gname != group {
			continue
		}
		rules := mapKey(g, "rules")
		if rules == nil || rules.Kind != yaml.SequenceNode {
			continue
		}
		for _, r := range rules.Content {
			if r.Kind != yaml.MappingNode {
				continue
			}
			alertNode := mapKey(r, "alert")
			if scalarValue(alertNode) != alertName {
				continue
			}
			return buildTarget(r, alertNode)
		}
	}
	return nil
}

func buildTarget(rule, alertNode *yaml.Node) *targetRule {
	t := &targetRule{
		alertLine:       alertNode.Line,
		insertAfterLine: alertNode.Line,
		indent:          "        ",
		flow:            rule.Style == yaml.FlowStyle,
	}
	// Infer indent from the alert key node column (1-based → spaces before key).
	if alertKey := keyNode(rule, "alert"); alertKey != nil && alertKey.Column > 1 {
		t.indent = strings.Repeat(" ", alertKey.Column-1)
	}
	if forVal := mapKey(rule, "for"); forVal != nil {
		t.forLine = forVal.Line
		t.forCol = forVal.Column
		t.insertAfterLine = forVal.Line
	} else if expr := mapKey(rule, "expr"); expr != nil {
		t.insertAfterLine = lastLineOf(expr)
	}
	if keepVal := mapKey(rule, "keep_firing_for"); keepVal != nil {
		t.keepLine = keepVal.Line
		t.keepCol = keepVal.Column
		if keepVal.Line > t.insertAfterLine {
			t.insertAfterLine = keepVal.Line
		}
	}
	return t
}

func lastLineOf(n *yaml.Node) int {
	if n == nil {
		return 0
	}
	max := n.Line
	var walk func(*yaml.Node)
	walk = func(x *yaml.Node) {
		if x == nil {
			return
		}
		if x.Line > max {
			max = x.Line
		}
		for _, c := range x.Content {
			walk(c)
		}
	}
	walk(n)
	return max
}

func keyNode(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i]
		}
	}
	return nil
}

func mapKey(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func scalarValue(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	return n.Value
}

// replaceScalarValue replaces the YAML scalar at col (1-based) with newVal,
// preserving any trailing line comment.
func replaceScalarValue(line string, col int, newVal string) string {
	if col < 1 {
		col = 1
	}
	idx := col - 1
	if idx > len(line) {
		idx = len(line)
	}
	// Find end of scalar: stop before comment or EOL.
	end := idx
	inQuote := byte(0)
	for end < len(line) {
		c := line[end]
		if inQuote != 0 {
			if c == inQuote && (end == 0 || line[end-1] != '\\') {
				inQuote = 0
			}
			end++
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			end++
			continue
		}
		if c == '#' {
			break
		}
		end++
	}
	// Trim trailing spaces before comment from the replaced span.
	for end > idx && (line[end-1] == ' ' || line[end-1] == '\t') {
		end--
	}
	prefix := line[:idx]
	suffix := line[end:]
	return prefix + newVal + suffix
}

// injectFlowKeys inserts "key: val" pairs before the closing `}` of a flow mapping line.
func injectFlowKeys(line string, pairs []string) string {
	if len(pairs) == 0 {
		return line
	}
	idx := strings.LastIndex(line, "}")
	if idx < 0 {
		return line + ", " + strings.Join(pairs, ", ")
	}
	return line[:idx] + ", " + strings.Join(pairs, ", ") + line[idx:]
}

func insertLine(lines []string, afterLine int, content string) []string {
	if afterLine < 0 {
		afterLine = 0
	}
	if afterLine > len(lines) {
		afterLine = len(lines)
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:afterLine]...)
	out = append(out, content)
	out = append(out, lines[afterLine:]...)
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

func validateYAML(raw []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func unifiedDiff(path, oldS, newS string) string {
	rel := path
	if i := strings.LastIndex(path, "/"); i >= 0 {
		rel = path[i+1:]
	}
	oldLines := splitLines(oldS)
	newLines := splitLines(newS)

	// Find first / last differing lines for a compact hunk with context.
	start := 0
	for start < len(oldLines) && start < len(newLines) && oldLines[start] == newLines[start] {
		start++
	}
	oldTail, newTail := len(oldLines), len(newLines)
	for oldTail > start && newTail > start && oldLines[oldTail-1] == newLines[newTail-1] {
		oldTail--
		newTail--
	}
	ctx := 3
	hunkOldStart := start - ctx
	if hunkOldStart < 0 {
		hunkOldStart = 0
	}
	hunkNewStart := start - ctx
	if hunkNewStart < 0 {
		hunkNewStart = 0
	}
	hunkOldEnd := oldTail + ctx
	if hunkOldEnd > len(oldLines) {
		hunkOldEnd = len(oldLines)
	}
	hunkNewEnd := newTail + ctx
	if hunkNewEnd > len(newLines) {
		hunkNewEnd = len(newLines)
	}

	var b strings.Builder
	b.WriteString("--- a/" + rel + "\n")
	b.WriteString("+++ b/" + rel + "\n")
	oldCount := hunkOldEnd - hunkOldStart
	newCount := hunkNewEnd - hunkNewStart
	b.WriteString(fmt.Sprintf("@@ -%d,%d +%d,%d @@\n", hunkOldStart+1, max(1, oldCount), hunkNewStart+1, max(1, newCount)))
	for k := hunkOldStart; k < start; k++ {
		b.WriteString(" " + oldLines[k] + "\n")
	}
	for k := start; k < oldTail; k++ {
		b.WriteString("-" + oldLines[k] + "\n")
	}
	for k := start; k < newTail; k++ {
		b.WriteString("+" + newLines[k] + "\n")
	}
	for k := oldTail; k < hunkOldEnd; k++ {
		b.WriteString(" " + oldLines[k] + "\n")
	}
	return b.String()
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	parts := strings.Split(s, "\n")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func splitLinesKeep(s string) []string {
	return splitLines(s)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// FromRecommendation builds a patch using analyze recommendation values.
func FromRecommendation(path, alert string, rec *analyze.Recommendation) (*Result, error) {
	return FromRecommendationOpts(path, alert, "", rec)
}

// FromRecommendationOpts allows matching a rule group.
func FromRecommendationOpts(path, alert, group string, rec *analyze.Recommendation) (*Result, error) {
	if rec == nil {
		return nil, fmt.Errorf("no recommendation")
	}
	if rec.SuggestedFor == 0 && rec.SuggestedKeep == 0 {
		return nil, fmt.Errorf("no suggested for/keep_firing_for duration")
	}
	return SuggestForFileOpts(path, alert, rec.SuggestedFor, rec.SuggestedKeep, Options{Group: group})
}
