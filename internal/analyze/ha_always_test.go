package analyze

import (
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/config"
	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func TestHAReplicaRulesDeduped(t *testing.T) {
	rule := prom.Rule{
		Name:     "DupAlert",
		Query:    "up == 0",
		Type:     "alerting",
		Duration: 60,
		Labels:   map[string]string{"severity": "warning"},
	}
	groups := []prom.RuleGroup{
		{Name: "g", File: "a.yml", Interval: 60, Rules: []prom.Rule{rule}},
		{Name: "g", File: "b.yml", Interval: 60, Rules: []prom.Rule{
			{Name: "DupAlert", Query: "up == 0", Type: "alerting", Duration: 60,
				Labels: map[string]string{"severity": "warning", "replica": "b"}},
		}},
	}
	idx := indexRulesMulti(groups)
	if got := len(idx["DupAlert"]); got != 1 {
		t.Fatalf("HA identical rules should dedupe to 1, got %d", got)
	}
}

func TestAlwaysFiringRequiresPerSeriesMajority(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	// 8 staggered series, each 50% duty — aggregate share looks high but none is always-on.
	st := AlertStats{
		AlertName:   "MatMultiSeries",
		WindowStart: start,
		WindowEnd:   end,
		Step:        time.Minute,
	}
	for i := 0; i < 8; i++ {
		var eps []Episode
		off := time.Duration(i) * 7 * time.Minute
		for t0 := start.Add(off); t0.Before(end); t0 = t0.Add(14 * time.Minute) {
			e := Episode{Start: t0, End: t0.Add(7 * time.Minute)}
			if e.End.After(end) {
				e.End = end
			}
			eps = append(eps, e)
			st.Episodes = append(st.Episodes, e)
		}
		st.LabelSets = append(st.LabelSets, LabelSetStats{
			Labels:   map[string]string{"instance": string(rune('a' + i))},
			Episodes: eps,
		})
	}
	st.ShareFiring = 0.9 // aggregate looks perpetual
	st.MedianDuration = 7 * time.Minute
	cfg, _ := config.Load("")
	fs := detectAlwaysFiring([]AlertStats{st}, cfg)
	if len(fs) != 0 {
		t.Fatalf("staggered multi-series must not be always_firing: %+v", fs)
	}
}

func TestAlwaysFiringTrueWhenEachSeriesPerpetual(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	st := AlertStats{
		AlertName:   "Stuck",
		WindowStart: start,
		WindowEnd:   end,
		Step:        time.Minute,
		ShareFiring: 0.99,
		Episodes:    []Episode{{Start: start, End: end}},
		LabelSets: []LabelSetStats{{
			Labels:   map[string]string{"instance": "a"},
			Episodes: []Episode{{Start: start, End: end}},
		}},
		MedianDuration: 24 * time.Hour,
	}
	cfg, _ := config.Load("")
	fs := detectAlwaysFiring([]AlertStats{st}, cfg)
	if len(fs) != 1 {
		t.Fatalf("expected always_firing, got %d", len(fs))
	}
}

func TestEvalIntervalPassedToStats(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	snap := &snapshot.Snapshot{
		Window: snapshot.WindowMeta{Start: start, End: end, Step: 15 * time.Second},
		Rules: []prom.RuleGroup{{
			Name: "slow", Interval: 300,
			Rules: []prom.Rule{{Name: "SlowAlert", Query: "up==0", Type: "alerting"}},
		}},
		Series: []prom.Series{{
			Metric: map[string]string{"alertname": "SlowAlert", "alertstate": "firing", "instance": "a"},
			Values: []prom.Sample{
				{T: start, V: 1},
				{T: start.Add(5 * time.Minute), V: 1},
				{T: start.Add(10 * time.Minute), V: 1},
			},
		}},
	}
	stats := BuildStats(snap)
	if len(stats) != 1 {
		t.Fatalf("stats=%d", len(stats))
	}
	if stats[0].EvalInterval != 5*time.Minute {
		t.Fatalf("EvalInterval=%s", stats[0].EvalInterval)
	}
	if len(stats[0].Episodes) != 1 {
		t.Fatalf("slow eval should merge to 1 episode, got %d", len(stats[0].Episodes))
	}
}
