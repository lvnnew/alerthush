package snapshot

import (
	"testing"

	"github.com/lvnnew/alerthush/internal/prom"
)

func TestNAlerting(t *testing.T) {
	if nAlerting(nil) != 0 {
		t.Fatal("nil groups")
	}
	groups := []prom.RuleGroup{{
		Name: "g",
		Rules: []prom.Rule{
			{Name: "A", Type: "alerting"},
			{Name: "R", Type: "recording"},
			{Name: "B"}, // type omitted → counts as alerting
		},
	}}
	if n := nAlerting(groups); n != 2 {
		t.Fatalf("nAlerting=%d want 2", n)
	}
}
