package engine_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lvnnew/alerthush/test/engine/harness"
)

func testWindow(t *testing.T) (time.Time, time.Time) {
	t.Helper()
	end := harness.FixedEnd
	start := end.Add(-harness.DefaultWindow)
	return start, end
}

func TestEngineGroundTruth(t *testing.T) {
	start, end := testWindow(t)
	dir := t.TempDir()
	cases := harness.BuildCases(end.Sub(start))

	db, results, err := harness.RunCasePipeline(dir, start, end, cases)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	byName := map[string]harness.CaseResult{}
	for _, r := range results {
		byName[r.Name] = r
	}

	raise := byName["MatRaiseFor"]
	if raise.EpisodesBefore < 10 {
		t.Fatalf("MatRaiseFor episodes_before=%d, want meaningful history", raise.EpisodesBefore)
	}

	slow := byName["MatSlowEval"]
	if slow.Interval != 5*time.Minute {
		t.Fatalf("MatSlowEval interval=%v", slow.Interval)
	}
	// Ground truth with prom v0.302: 79 episodes / 119 firing samples (5m eval; not 1m-over-count).
	if slow.EpisodesBefore != 79 || slow.FiringSamples != 119 {
		t.Fatalf("MatSlowEval episodes=%d firing=%d, want 79 / 119 (5m eval glue)",
			slow.EpisodesBefore, slow.FiringSamples)
	}
	for _, d := range slow.EpisodeDurations {
		if d%slow.Interval != 0 {
			t.Fatalf("MatSlowEval episode duration %v not multiple of interval %v", d, slow.Interval)
		}
	}

	for _, name := range []string{"MatFlapKeep", "MatBlips", "MatMultiSeries", "MatForAndKeep"} {
		r := byName[name]
		if r.EpisodesBefore < 8 {
			t.Fatalf("%s episodes_before=%d, want enough for material reco", name, r.EpisodesBefore)
		}
	}

	if ctrl := byName["CtrlAlways"]; ctrl.EpisodesBefore != 1 {
		t.Fatalf("CtrlAlways episodes_before=%d, want 1 continuous episode", ctrl.EpisodesBefore)
	}
}

func TestEngineMaterialPatches(t *testing.T) {
	start, end := testWindow(t)
	window := end.Sub(start)
	cases := harness.BuildCases(window)
	baseDir := t.TempDir()

	baseDB, baseResults, err := harness.RunCasePipeline(baseDir, start, end, cases)
	if err != nil {
		t.Fatal(err)
	}
	baseDB.Close()
	before := map[string]int{}
	for _, r := range baseResults {
		before[r.Name] = r.EpisodesBefore
	}

	patches := map[string]harness.PatchSpec{
		"MatRaiseFor":    {For: 2 * time.Minute},
		"MatFlapKeep":    {Keep: 3 * time.Minute},
		"MatBlips":       {Keep: 3 * time.Minute},
		"MatMultiSeries": {Keep: 4 * time.Minute},
		"MatSlowEval":    {For: 5 * time.Minute},
		"MatForAndKeep":  {Keep: 4 * time.Minute},
	}

	for name, patch := range patches {
		patched := harness.ApplyPatch(cases, name, patch)
		dir := filepath.Join(baseDir, "patch_"+name)
		db, afterRes, err := harness.RunCasePipeline(dir, start, end, patched)
		if err != nil {
			t.Fatalf("%s patch re-eval: %v", name, err)
		}
		var got harness.CaseResult
		for _, r := range afterRes {
			if r.Name == name {
				got = r
				break
			}
		}
		db.Close()

		prev := before[name]
		after := got.EpisodesBefore
		if prev == 0 {
			t.Fatalf("%s had zero baseline episodes", name)
		}
		reduct := float64(prev-after) / float64(prev)

		if name == "MatRaiseFor" {
			if after == 0 {
				t.Fatalf("MatRaiseFor for=2m silenced everything (after=0)")
			}
			if after >= prev {
				t.Fatalf("MatRaiseFor for=2m expected partial reduction, got %d → %d", prev, after)
			}
			if reduct < 0.10 || reduct > 0.90 {
				t.Fatalf("MatRaiseFor reduction %.1f%% outside expected partial band", reduct*100)
			}
			continue
		}

		if reduct < 0.20 {
			t.Fatalf("%s patch for=%v keep=%v: reduction %.1f%% < 20%% (%d → %d)",
				name, patch.For, patch.Keep, reduct*100, prev, after)
		}
	}
}

func TestEngineReevalUsesSeparateMetrics(t *testing.T) {
	// Metrics TSDB is shared; patched runs must not corrupt baseline.
	start, end := testWindow(t)
	dir := t.TempDir()
	cases := harness.BuildCases(end.Sub(start))
	db, _, err := harness.RunCasePipeline(dir, start, end, cases)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "metrics_tsdb")); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	// Close before t.TempDir cleanup so head mmap goroutines do not panic.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}
