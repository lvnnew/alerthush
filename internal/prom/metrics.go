package prom

import (
	"strings"

	"github.com/prometheus/prometheus/promql/parser"
)

// ExtractMetricSelectors returns metric names from vector/matrix selectors in a PromQL expression.
// Skips absent()/absent_over_time() arguments and metrics only used behind `or vector(...)` fallbacks
// when the primary side already references real selectors we keep.
func ExtractMetricSelectors(query string) ([]string, error) {
	expr, err := parser.ParseExpr(query)
	if err != nil {
		return nil, err
	}
	skip := map[parser.Node]struct{}{}
	markAbsentArgs(expr, skip)

	seen := map[string]struct{}{}
	var out []string
	parser.Inspect(expr, func(node parser.Node, path []parser.Node) error {
		if node == nil {
			return nil
		}
		if _, ok := skip[node]; ok {
			return nil
		}
		switch n := node.(type) {
		case *parser.VectorSelector:
			name := n.Name
			if name == "" || strings.HasPrefix(name, "__") {
				return nil
			}
			if isFallbackOnly(path) {
				return nil
			}
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				out = append(out, name)
			}
		case *parser.MatrixSelector:
			vs, ok := n.VectorSelector.(*parser.VectorSelector)
			if !ok || vs == nil {
				return nil
			}
			name := vs.Name
			if name == "" || strings.HasPrefix(name, "__") {
				return nil
			}
			if _, ok := skip[vs]; ok {
				return nil
			}
			if isFallbackOnly(path) {
				return nil
			}
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				out = append(out, name)
			}
		}
		return nil
	})
	return out, nil
}

func markAbsentArgs(expr parser.Expr, skip map[parser.Node]struct{}) {
	parser.Inspect(expr, func(node parser.Node, _ []parser.Node) error {
		call, ok := node.(*parser.Call)
		if !ok || call.Func == nil {
			return nil
		}
		switch strings.ToLower(call.Func.Name) {
		case "absent", "absent_over_time":
			for _, a := range call.Args {
				markSubtree(a, skip)
			}
		}
		return nil
	})
}

func markSubtree(node parser.Node, skip map[parser.Node]struct{}) {
	parser.Inspect(node, func(n parser.Node, _ []parser.Node) error {
		if n != nil {
			skip[n] = struct{}{}
		}
		return nil
	})
}

// isFallbackOnly reports selectors that appear only on the RHS of `or vector(...)`.
func isFallbackOnly(path []parser.Node) bool {
	for i := len(path) - 1; i >= 0; i-- {
		bin, ok := path[i].(*parser.BinaryExpr)
		if !ok || bin.Op != parser.LOR {
			continue
		}
		// If this node is under RHS and RHS is vector()/number, treat as fallback.
		if i+1 >= len(path) {
			continue
		}
		if path[i+1] == bin.RHS && isVectorLiteral(bin.RHS) {
			return true
		}
	}
	return false
}

func isVectorLiteral(expr parser.Expr) bool {
	switch n := expr.(type) {
	case *parser.Call:
		return n.Func != nil && strings.EqualFold(n.Func.Name, "vector")
	case *parser.NumberLiteral:
		return true
	default:
		return false
	}
}
