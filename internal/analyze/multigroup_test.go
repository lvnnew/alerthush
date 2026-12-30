package analyze

import (
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func TestSameAlertNameTwoGroupsAmbiguous(t *testing.T) {
	end := time.Now()
	start := end.Add(-time.Hour)
	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{Start: start, End: end, Step: time.Minute, AvailableStart: start},
		Rules: []prom.RuleGroup{
			{Name: "g1", Rules: []prom.Rule{{Name: "Dup", Type: "alerting", Labels: map[string]string{"team": "a"}}}},
			{Name: "g2", Rules: []prom.Rule{{Name: "Dup", Type: "alerting", Labels: map[string]string{"team": "b"}}}},
		},
		Series: []prom.Series{{
			Metric: map[string]string{"alertname": "Dup", "alertstate": "firing", "instance": "x"},
			Values: []prom.Sample{{T: start, V: 1}, {T: start.Add(time.Minute), V: 1}},
		}},
	}
	stats := BuildStats(snap)
	var amb bool
	for _, s := range stats {
		if s.AlertName == "Dup" && s.Ambiguous {
			amb = true
		}
	}
	if !amb {
		t.Fatalf("expected ambiguous stats: %+v", stats)
	}
	res := Analyze(snap, nil)
	for _, f := range res.Findings {
		if f.AlertName == "Dup" && f.Recommendation != nil {
			t.Fatal("recommendations must be skipped for ambiguous names")
		}
	}
}

func TestSameAlertNameDistinguishedByLabels(t *testing.T) {
	end := time.Now()
	start := end.Add(-time.Hour)
	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{Start: start, End: end, Step: time.Minute, AvailableStart: start},
		Rules: []prom.RuleGroup{
			{Name: "g1", Rules: []prom.Rule{{Name: "Dup", Type: "alerting", Labels: map[string]string{"cluster": "prod"}}}},
			{Name: "g2", Rules: []prom.Rule{{Name: "Dup", Type: "alerting", Labels: map[string]string{"cluster": "dr"}}}},
		},
		Series: []prom.Series{
			{Metric: map[string]string{"alertname": "Dup", "alertstate": "firing", "cluster": "prod"}, Values: []prom.Sample{{T: start, V: 1}}},
			{Metric: map[string]string{"alertname": "Dup", "alertstate": "firing", "cluster": "dr"}, Values: []prom.Sample{{T: start, V: 1}}},
		},
	}
	stats := BuildStats(snap)
	var g1, g2 bool
	for _, s := range stats {
		if s.AlertName != "Dup" || s.Ambiguous {
			continue
		}
		if s.Group == "g1" {
			g1 = true
		}
		if s.Group == "g2" {
			g2 = true
		}
	}
	if !g1 || !g2 {
		t.Fatalf("expected separate groups: %+v", stats)
	}
}
