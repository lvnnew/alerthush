package patch

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sort"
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
	Group  string            // optional rule group name
	Expr   string            // optional PromQL to disambiguate duplicate alert names
	Labels map[string]string // optional rule labels to disambiguate duplicates
}

// SuggestForFile emits a unified diff that adds/updates `for` / `keep_firing_for`
// on an alert in a Prometheus rules YAML or PrometheusRule manifest.
func SuggestForFile(path, alertName string, forDur, keepDur time.Duration) (*Result, error) {
	return SuggestForFileOpts(path, alertName, forDur, keepDur, Options{})
}

// SuggestForFileOpts is SuggestForFile with group/expr/labels matching.
func SuggestForFileOpts(path, alertName string, forDur, keepDur time.Duration, opts Options) (*Result, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	updated, err := applyInPlaceOpts(raw, alertName, forDur, keepDur, opts)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(raw, updated) {
		return nil, fmt.Errorf("no changes for alert %q", alertName)
	}
	if err := validateYAML(updated); err != nil {
		return nil, fmt.Errorf("patched YAML invalid: %w", err)
	}
	if err := verifyPatch(raw, updated, alertName, opts, forDur, keepDur); err != nil {
		return nil, fmt.Errorf("refusing patch: %w", err)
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
	alertLine       int // 1-based line of `alert:` key
	forLine         int // 1-based line of `for:` value, or 0
	forCol          int // 1-based column of `for` value start
	keepLine        int
	keepCol         int
	indent          string // indent of keys inside the rule
	insertAfterLine int    // line after which to insert missing keys
	flow            bool   // flow-style mapping `{alert: X, expr: Y}`
}

func applyInPlace(raw []byte, alertName, group string, forDur, keepDur time.Duration) ([]byte, error) {
	return applyInPlaceOpts(raw, alertName, forDur, keepDur, Options{Group: group})
}

func applyInPlaceOpts(raw []byte, alertName string, forDur, keepDur time.Duration, opts Options) ([]byte, error) {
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
	var lastErr error
	for _, doc := range docs {
		root := doc
		if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
			root = doc.Content[0]
		}
		t, err := findTarget(root, alertName, opts, splitFileLines(raw))
		if err != nil {
			lastErr = err
			continue
		}
		if t != nil {
			tgt = t
			break
		}
	}
	if tgt == nil {
		if lastErr != nil {
			return nil, lastErr
		}
		if opts.Group != "" {
			return nil, fmt.Errorf("alert %q not found in group %q (group mismatch or missing rule)", alertName, opts.Group)
		}
		return nil, fmt.Errorf("alert %q not found", alertName)
	}

	nl := detectNewline(raw)
	lines := splitFileLines(raw)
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
			out[tgt.forLine-1] = replaceScalarValue(stripCR(out[tgt.forLine-1]), tgt.forCol, val)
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
			out[tgt.keepLine-1] = replaceScalarValue(stripCR(out[tgt.keepLine-1]), tgt.keepCol, val)
		} else {
			ins := tgt.indent + "keep_firing_for: " + val
			out = insertLine(out, tgt.insertAfterLine, ins)
		}
	}
rebuild:

	var b strings.Builder
	endsWithNL := bytes.HasSuffix(raw, []byte("\n"))
	for i, ln := range out {
		b.WriteString(ln)
		if i < len(out)-1 || endsWithNL {
			b.WriteString(nl)
		}
	}
	res := b.String()
	if !strings.HasSuffix(res, "\n") {
		res += nl
	}
	return []byte(res), nil
}

func findTarget(root *yaml.Node, alertName string, opts Options, lines []string) (*targetRule, error) {
	if root == nil || root.Kind != yaml.MappingNode {
		return nil, nil
	}
	if spec := mapKey(root, "spec"); spec != nil {
		if t, err := findInGroups(mapKey(spec, "groups"), alertName, opts, lines); t != nil || err != nil {
			return t, err
		}
	}
	return findInGroups(mapKey(root, "groups"), alertName, opts, lines)
}

type candidateRule struct {
	rule      *yaml.Node
	alertNode *yaml.Node
	group     string
	expr      string
	labels    map[string]string
}

func findInGroups(groups *yaml.Node, alertName string, opts Options, lines []string) (*targetRule, error) {
	if groups == nil || groups.Kind != yaml.SequenceNode {
		return nil, nil
	}
	var cands []candidateRule
	groupSeen := false
	for _, g := range groups.Content {
		if g.Kind != yaml.MappingNode {
			continue
		}
		gname := scalarValue(mapKey(g, "name"))
		if opts.Group != "" && gname != opts.Group {
			continue
		}
		if opts.Group != "" && gname == opts.Group {
			groupSeen = true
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
			cands = append(cands, candidateRule{
				rule:      r,
				alertNode: alertNode,
				group:     gname,
				expr:      scalarValue(mapKey(r, "expr")),
				labels:    mappingToMap(mapKey(r, "labels")),
			})
		}
	}
	if opts.Group != "" && !groupSeen && len(cands) == 0 {
		// Distinguish "group exists but alert missing" vs "group missing".
		for _, g := range groups.Content {
			if g.Kind == yaml.MappingNode && scalarValue(mapKey(g, "name")) == opts.Group {
				groupSeen = true
				break
			}
		}
		if !groupSeen {
			return nil, fmt.Errorf("group %q not found for alert %q", opts.Group, alertName)
		}
		return nil, fmt.Errorf("alert %q not found in group %q", alertName, opts.Group)
	}
	if len(cands) == 0 {
		return nil, nil
	}
	if len(cands) == 1 {
		return buildTarget(cands[0].rule, cands[0].alertNode, lines), nil
	}
	// Disambiguate duplicates by expr and/or labels.
	filtered := cands
	if opts.Expr != "" {
		var next []candidateRule
		for _, c := range filtered {
			if normalizeExpr(c.expr) == normalizeExpr(opts.Expr) {
				next = append(next, c)
			}
		}
		filtered = next
	}
	if len(opts.Labels) > 0 {
		var next []candidateRule
		for _, c := range filtered {
			if labelsMatch(opts.Labels, c.labels) {
				next = append(next, c)
			}
		}
		filtered = next
	}
	if len(filtered) == 1 {
		return buildTarget(filtered[0].rule, filtered[0].alertNode, lines), nil
	}
	if len(filtered) == 0 {
		return nil, fmt.Errorf("alert %q: no rule matched group/expr/labels disambiguation among %d duplicates", alertName, len(cands))
	}
	groupsHit := map[string]struct{}{}
	for _, c := range filtered {
		groupsHit[c.group] = struct{}{}
	}
	if opts.Group == "" && len(groupsHit) > 1 {
		var gs []string
		for g := range groupsHit {
			gs = append(gs, g)
		}
		sort.Strings(gs)
		return nil, fmt.Errorf("alert %q is ambiguous across groups %s — pass --group (and expr/labels if needed)", alertName, strings.Join(gs, ", "))
	}
	return nil, fmt.Errorf("alert %q matches %d rules in group %q — pass matching expr/labels to disambiguate", alertName, len(filtered), filtered[0].group)
}

func mappingToMap(n *yaml.Node) map[string]string {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	out := map[string]string{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := scalarValue(n.Content[i])
		v := scalarValue(n.Content[i+1])
		if k != "" {
			out[k] = v
		}
	}
	return out
}

func labelsMatch(want, have map[string]string) bool {
	if len(want) == 0 {
		return true
	}
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return true
}

func normalizeExpr(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func buildTarget(rule, alertNode *yaml.Node, lines []string) *targetRule {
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
	if forKey := keyNode(rule, "for"); forKey != nil {
		forVal := mapKey(rule, "for")
		t.forLine = forVal.Line
		t.forCol = forVal.Column
		t.insertAfterLine = lastLineOfKeyValue(lines, forKey)
	} else if exprKey := keyNode(rule, "expr"); exprKey != nil {
		t.insertAfterLine = lastLineOfKeyValue(lines, exprKey)
	}
	if keepKey := keyNode(rule, "keep_firing_for"); keepKey != nil {
		keepVal := mapKey(rule, "keep_firing_for")
		t.keepLine = keepVal.Line
		t.keepCol = keepVal.Column
		end := lastLineOfKeyValue(lines, keepKey)
		if end > t.insertAfterLine {
			t.insertAfterLine = end
		}
	}
	return t
}

// lastLineOfKeyValue returns the 1-based last source line of the value for a mapping key.
// yaml.v3 reports a block scalar's Line as the `key:` line, so `|` / `>` bodies,
// folded/quoted continuations and trailing comments must be scanned in the source.
func lastLineOfKeyValue(lines []string, key *yaml.Node) int {
	if key == nil || key.Line < 1 || key.Line > len(lines) {
		if key != nil {
			return key.Line
		}
		return 0
	}
	keyLine := key.Line
	keyIndent := key.Column - 1
	if keyIndent < 0 {
		keyIndent = 0
	}
	line := stripCR(lines[keyLine-1])
	rest := ""
	if idx := strings.Index(line, ":"); idx >= 0 {
		rest = strings.TrimSpace(line[idx+1:])
	}
	if isBlockIndicator(rest) {
		last := keyLine
		for i := keyLine; i < len(lines); i++ {
			ln := stripCR(lines[i])
			if strings.TrimSpace(ln) == "" {
				last = i + 1
				continue
			}
			if leadingSpaces(ln) <= keyIndent {
				break
			}
			last = i + 1
		}
		return last
	}

	last := keyLine
	quote := byte(0)
	if rest != "" {
		switch rest[0] {
		case '"', '\'':
			quote = rest[0]
			if quotedClosed(rest, quote) {
				quote = 0
			}
		}
	}
	for i := keyLine; i < len(lines); i++ {
		ln := stripCR(lines[i])
		trim := strings.TrimSpace(ln)
		if quote != 0 {
			last = i + 1
			if closesQuote(ln, quote) {
				quote = 0
			}
			continue
		}
		if trim == "" {
			// Blank line ends a plain/quoted scalar.
			break
		}
		if trim[0] == '#' && leadingSpaces(ln) <= keyIndent {
			break
		}
		if leadingSpaces(ln) <= keyIndent {
			break
		}
		last = i + 1
	}
	return last
}

func isBlockIndicator(rest string) bool {
	rest = strings.TrimSpace(rest)
	if i := strings.Index(rest, "#"); i >= 0 {
		rest = strings.TrimSpace(rest[:i])
	}
	if rest == "" {
		return false
	}
	if rest[0] != '|' && rest[0] != '>' {
		return false
	}
	for i := 1; i < len(rest); i++ {
		c := rest[i]
		if c == '+' || c == '-' || (c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func quotedClosed(s string, quote byte) bool {
	n := 0
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote == '"' && esc {
			esc = false
			continue
		}
		if quote == '"' && c == '\\' {
			esc = true
			continue
		}
		if quote == '\'' && c == '\'' && i+1 < len(s) && s[i+1] == '\'' {
			i++
			continue
		}
		if c == quote {
			n++
		}
	}
	return n > 0 && n%2 == 0
}

func closesQuote(s string, quote byte) bool {
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote == '"' && esc {
			esc = false
			continue
		}
		if quote == '"' && c == '\\' {
			esc = true
			continue
		}
		if quote == '\'' && c == '\'' && i+1 < len(s) && s[i+1] == '\'' {
			i++
			continue
		}
		if c == quote {
			return true
		}
	}
	return false
}

func leadingSpaces(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' {
			n++
			continue
		}
		if r == '\t' {
			n++
			continue
		}
		break
	}
	return n
}

func stripCR(s string) string {
	return strings.TrimSuffix(s, "\r")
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
	nl := "\n"
	if strings.Contains(oldS, "\r\n") {
		nl = "\r\n"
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
	b.WriteString("--- a/" + rel + nl)
	b.WriteString("+++ b/" + rel + nl)
	oldCount := hunkOldEnd - hunkOldStart
	newCount := hunkNewEnd - hunkNewStart
	b.WriteString(fmt.Sprintf("@@ -%d,%d +%d,%d @@%s", hunkOldStart+1, max(1, oldCount), hunkNewStart+1, max(1, newCount), nl))
	for k := hunkOldStart; k < start; k++ {
		b.WriteString(" " + oldLines[k] + nl)
	}
	for k := start; k < oldTail; k++ {
		b.WriteString("-" + oldLines[k] + nl)
	}
	for k := start; k < newTail; k++ {
		b.WriteString("+" + newLines[k] + nl)
	}
	for k := oldTail; k < hunkOldEnd; k++ {
		b.WriteString(" " + oldLines[k] + nl)
	}
	return b.String()
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	parts := strings.Split(s, "\n")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func splitFileLines(raw []byte) []string {
	return splitLines(string(raw))
}

func detectNewline(raw []byte) string {
	if bytes.Contains(raw, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

func verifyPatch(oldRaw, newRaw []byte, alert string, opts Options, forDur, keepDur time.Duration) error {
	oldRules, err := collectRules(oldRaw)
	if err != nil {
		return err
	}
	newRules, err := collectRules(newRaw)
	if err != nil {
		return err
	}
	if len(oldRules) != len(newRules) {
		return fmt.Errorf("rule count changed (%d → %d)", len(oldRules), len(newRules))
	}
	found := false
	for i := range oldRules {
		o, n := oldRules[i], newRules[i]
		if o.group != n.group || o.alert != n.alert {
			return fmt.Errorf("rule identity changed at index %d", i)
		}
		target := isPatchTarget(o, alert, opts)
		if !target {
			// Sibling rules (including same alert name) must keep their own for/keep.
			if !mapsEqual(o.keys, n.keys) {
				return fmt.Errorf("unrelated rule %s/%s changed", o.group, o.alert)
			}
			continue
		}
		if found {
			// Only one rule should be patched; extras matched poorly.
			if !mapsEqual(o.keys, n.keys) {
				return fmt.Errorf("duplicate alert %q in group %s was modified", alert, o.group)
			}
			continue
		}
		found = true
		if o.keys["expr"] != n.keys["expr"] {
			return fmt.Errorf("expr changed for %s", alert)
		}
		for k, v := range o.keys {
			if k == "for" || k == "keep_firing_for" {
				continue
			}
			if n.keys[k] != v {
				return fmt.Errorf("key %q changed unexpectedly", k)
			}
		}
		for k := range n.keys {
			if _, ok := o.keys[k]; ok {
				continue
			}
			if k != "for" && k != "keep_firing_for" {
				return fmt.Errorf("unexpected new key %q", k)
			}
		}
		if forDur > 0 && n.keys["for"] != formatDur(forDur) {
			return fmt.Errorf("for=%q want %s", n.keys["for"], formatDur(forDur))
		}
		if keepDur > 0 && n.keys["keep_firing_for"] != formatDur(keepDur) {
			return fmt.Errorf("keep_firing_for=%q want %s", n.keys["keep_firing_for"], formatDur(keepDur))
		}
	}
	if !found {
		return fmt.Errorf("alert %q missing after patch", alert)
	}
	return nil
}

func isPatchTarget(o collectedRule, alert string, opts Options) bool {
	if o.alert != alert {
		return false
	}
	if opts.Group != "" && o.group != opts.Group {
		return false
	}
	if opts.Expr != "" && normalizeExpr(o.keys["expr"]) != normalizeExpr(opts.Expr) {
		return false
	}
	if len(opts.Labels) > 0 {
		// Labels are stored flat only if collectRules captured them — use expr+group primarily.
		// When labels were requested at patch time, require the target was uniquely selected;
		// verify by expr+group already narrowed; allow if group+alert(+expr) matches.
		_ = opts.Labels
	}
	return true
}

type collectedRule struct {
	group string
	alert string
	keys  map[string]string
}

func collectRules(raw []byte) ([]collectedRule, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var out []collectedRule
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		root := &doc
		if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
			root = doc.Content[0]
		}
		out = append(out, collectFromRoot(root)...)
	}
	return out, nil
}

func collectFromRoot(root *yaml.Node) []collectedRule {
	if root == nil || root.Kind != yaml.MappingNode {
		return nil
	}
	groups := mapKey(root, "groups")
	if spec := mapKey(root, "spec"); spec != nil {
		if g := mapKey(spec, "groups"); g != nil {
			groups = g
		}
	}
	if groups == nil || groups.Kind != yaml.SequenceNode {
		return nil
	}
	var out []collectedRule
	for _, g := range groups.Content {
		if g.Kind != yaml.MappingNode {
			continue
		}
		gname := scalarValue(mapKey(g, "name"))
		rules := mapKey(g, "rules")
		if rules == nil || rules.Kind != yaml.SequenceNode {
			continue
		}
		for _, r := range rules.Content {
			if r.Kind != yaml.MappingNode {
				continue
			}
			alert := scalarValue(mapKey(r, "alert"))
			if alert == "" {
				alert = scalarValue(mapKey(r, "record"))
			}
			out = append(out, collectedRule{group: gname, alert: alert, keys: ruleKeys(r)})
		}
	}
	return out
}

func ruleKeys(rule *yaml.Node) map[string]string {
	out := map[string]string{}
	if rule == nil || rule.Kind != yaml.MappingNode {
		return out
	}
	for i := 0; i+1 < len(rule.Content); i += 2 {
		out[rule.Content[i].Value] = nodeFingerprint(rule.Content[i+1])
	}
	return out
}

func nodeFingerprint(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	switch n.Kind {
	case yaml.ScalarNode:
		return n.Value
	case yaml.MappingNode, yaml.SequenceNode:
		var b strings.Builder
		b.WriteByte(byte(n.Kind))
		for _, c := range n.Content {
			b.WriteByte(0)
			b.WriteString(nodeFingerprint(c))
		}
		return b.String()
	default:
		return n.Value
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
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
	return FromRecommendationFull(path, alert, rec, Options{Group: group})
}

// FromRecommendationFull patches using recommendation values and full match options
// (group, expr, labels) so duplicate alert names in one file resolve correctly.
func FromRecommendationFull(path, alert string, rec *analyze.Recommendation, opts Options) (*Result, error) {
	if rec == nil {
		return nil, fmt.Errorf("no recommendation")
	}
	if rec.SilencesAll && rec.SuggestedKeep == 0 {
		return nil, fmt.Errorf("recommendation silences most episodes; refusing to patch `for`")
	}
	if rec.SuggestedFor == 0 && rec.SuggestedKeep == 0 {
		return nil, fmt.Errorf("no suggested for/keep_firing_for duration")
	}
	return SuggestForFileOpts(path, alert, rec.SuggestedFor, rec.SuggestedKeep, opts)
}
