package engine_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/test/engine/harness"
)

func TestSuggestForPredictedVsEngine(t *testing.T) {
	start, end := testWindow(t)
	window := end.Sub(start)
	cases := harness.BuildCases(window)
	dir := t.TempDir()

	db, _, err := harness.RunCasePipeline(dir, start, end, cases)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Fine step so pending/firing samples reconstruct condition windows well.
	step := 15 * time.Second
	snap, err := harness.SnapshotFromTSDB(db, start, end, cases, step)
	if err != nil {
		t.Fatal(err)
	}

	stats := analyze.BuildStats(snap)
	byName := map[string]analyze.AlertStats{}
	for _, st := range stats {
		if !st.Ambiguous {
			byName[st.AlertName] = st
		}
	}

	var rows []string
	rows = append(rows, "alert|pred_for|pred_keep|pred_after|engine_after|match")
	fail := false

	for _, c := range cases {
		if !c.WantMaterial {
			continue
		}
		st, ok := byName[c.Name]
		if !ok {
			t.Fatalf("missing stats for %s", c.Name)
		}
		rec := analyze.SuggestFor(st, nil)
		if rec == nil {
			t.Fatalf("%s: WantMaterial but SuggestFor returned nil", c.Name)
		}
		// Near-silence via `for` may prefer keep_firing_for; that sets SilencesAll on the
		// for-path warning but still carries a real keep suggestion — allow that.
		if rec.SilencesAll && rec.SuggestedFor == 0 && rec.SuggestedKeep == 0 {
			t.Fatalf("%s: silence warning without a keep/for patch", c.Name)
		}
		if rec.SuggestedFor == 0 && rec.SuggestedKeep == 0 {
			t.Fatalf("%s: recommendation has no for/keep value", c.Name)
		}

		patch := harness.PatchSpec{For: c.For, Keep: c.Keep}
		if rec.SuggestedFor > 0 {
			patch.For = rec.SuggestedFor
			patch.Keep = c.Keep // single-knob: don't also change keep
		} else if rec.SuggestedKeep > 0 {
			patch.Keep = rec.SuggestedKeep
		}
		patched := harness.ApplyPatch(cases, c.Name, patch)
		patchDir := filepath.Join(dir, "suggest_"+c.Name)
		pdb, patchedRes, err := harness.RunCasePipeline(patchDir, start, end, patched)
		if err != nil {
			t.Fatal(err)
		}
		var engineAfter int
		for _, r := range patchedRes {
			if r.Name == c.Name {
				engineAfter = r.EpisodesBefore
				break
			}
		}
		pdb.Close()

		predAfter := rec.EpisodesAfter
		match := "ok"
		delta := absInt(predAfter - engineAfter)
		tol := maxInt(3, predAfter/5+2)
		if delta > tol {
			match = fmt.Sprintf("delta=%d", delta)
			fail = true
		}

		rows = append(rows, fmt.Sprintf("%s|%s|%s|%d|%d|%s",
			c.Name,
			rec.SuggestedForHuman,
			rec.SuggestedKeepHuman,
			predAfter,
			engineAfter,
			match,
		))

		if c.Name == "MatRaiseFor" {
			if engineAfter == 0 {
				t.Fatal("MatRaiseFor engine re-eval after SuggestFor patch silenced everything")
			}
			if rec.SuggestedFor != 2*time.Minute {
				t.Fatalf("MatRaiseFor suggested for=%s want 2m", rec.SuggestedFor)
			}
		}
	}

	table := strings.Join(rows, "\n")
	t.Log("\n" + table)
	_ = os.WriteFile(filepath.Join(dir, "pred_vs_engine.tsv"), []byte(table+"\n"), 0o644)
	if fail {
		t.Fatal("predicted-vs-engine table has mismatches (see log)")
	}
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func TestSuggestForPrintsOnVerbose(t *testing.T) {
	if os.Getenv("ENGINE_PRINT_SUGGEST") == "" {
		t.Skip("set ENGINE_PRINT_SUGGEST=1 to print predicted-vs-actual table")
	}
	TestSuggestForPredictedVsEngine(t)
}
