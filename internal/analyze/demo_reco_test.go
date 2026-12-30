package analyze

import (
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/snapshot"
)

func TestDemoHasRealForAndKeepFiringWins(t *testing.T) {
	snap := snapshot.GenerateDemo(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	stats := BuildStats(snap)
	by := map[string]AlertStats{}
	for _, s := range stats {
		by[s.AlertName+"\t"+s.Group] = s
	}
	acme := by["AcmeAPIHighLatency\tacme.api"]
	rec := SuggestFor(acme, nil)
	if rec == nil || rec.SilencesAll || rec.SuggestedFor <= 0 || rec.EpisodesAfter <= 0 || rec.EpisodesAfter >= rec.EpisodesBefore {
		t.Fatalf("expected a real for win for AcmeAPIHighLatency, got %#v (eps=%d gap=%s)", rec, len(acme.Episodes), acme.MedianGap)
	}
	pods := by["GlobexPodRestarts\tglobex.kube"]
	prec := SuggestFor(pods, nil)
	if prec == nil || prec.SuggestedKeep <= 0 || prec.EpisodesAfter >= len(pods.Episodes) {
		t.Fatalf("expected per-series keep_firing_for win for GlobexPodRestarts, eps=%d gap=%s rec=%#v",
			len(pods.Episodes), pods.MedianGap, prec)
	}
	for _, ls := range TopOffenders(acme, 10) {
		if len(ls.Episodes) == 0 {
			t.Fatal("top offenders must omit zero-episode label sets")
		}
	}
}
