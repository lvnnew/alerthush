//go:build e2e

package e2e_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/config"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

// TestBackfilledFlapCounts verifies exact episode reconstruction against Prometheus 3.3.1
// with OpenMetrics-backfilled ALERTS history (1m on / 1m off for 3h → 90 episodes).
func TestBackfilledFlapCounts(t *testing.T) {
	dir := t.TempDir()
	promBin := ensurePrometheus(t, dir)
	promtool := filepath.Join(filepath.Dir(promBin), "promtool")
	if _, err := os.Stat(promtool); err != nil {
		t.Skip("promtool not found next to prometheus binary")
	}

	mustCopy(t, mustAbs(t, "prometheus.yml"), filepath.Join(dir, "prometheus.yml"))
	mustCopy(t, mustAbs(t, "rules.yml"), filepath.Join(dir, "rules.yml"))

	end := time.Now().UTC().Truncate(time.Minute)
	start := end.Add(-3 * time.Hour)
	omPath := filepath.Join(dir, "alerts.om")
	writeFlapOpenMetrics(t, omPath, "E2EBackfillFlap", start, end, time.Minute, time.Minute)
	expectedEpisodes := int(end.Sub(start) / (2 * time.Minute))
	if expectedEpisodes < 80 {
		t.Fatalf("expected ~90 episodes fixture, got plan=%d", expectedEpisodes)
	}

	blocksDir := filepath.Join(dir, "blocks")
	_ = os.MkdirAll(blocksDir, 0o755)
	cmd := exec.Command(promtool, "tsdb", "create-blocks-from", "openmetrics", omPath, blocksDir)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("promtool backfill: %v\n%s", err, out)
	}
	// Move blocks into TSDB path.
	dataDir := filepath.Join(dir, "data")
	_ = os.MkdirAll(dataDir, 0o755)
	entries, _ := os.ReadDir(blocksDir)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		src := filepath.Join(blocksDir, e.Name())
		dst := filepath.Join(dataDir, e.Name())
		if err := os.Rename(src, dst); err != nil {
			// fallback copy
			_ = exec.Command("cp", "-a", src, dst).Run()
		}
	}

	port := "19091"
	url := "http://127.0.0.1:" + port
	prom := exec.Command(promBin,
		"--config.file="+filepath.Join(dir, "prometheus.yml"),
		"--storage.tsdb.path="+dataDir,
		"--web.listen-address=127.0.0.1:"+port,
		"--storage.tsdb.retention.time=7d",
		"--web.enable-lifecycle",
		// Backfilled gauges lack rule stale markers; keep lookback below off-gap
		// so query_range does not glue 1m flaps into one episode.
		"--query.lookback-delta=20s",
	)
	prom.Dir = dir
	prom.Stdout = os.Stdout
	prom.Stderr = os.Stderr
	if err := prom.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = prom.Process.Kill()
		_, _ = prom.Process.Wait()
	}()
	waitReady(t, url, 60*time.Second)

	snap, err := snapshot.Scan(context.Background(), snapshot.ScanOptions{
		URL:             url,
		Window:          5 * time.Hour,
		Step:            15 * time.Second,
		SkipMetricCheck: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load("")
	res := analyze.Analyze(snap, cfg)

	var flapStats *analyze.AlertStats
	for i := range res.Stats {
		if res.Stats[i].AlertName == "E2EBackfillFlap" {
			flapStats = &res.Stats[i]
			break
		}
	}
	if flapStats == nil {
		t.Fatalf("E2EBackfillFlap missing from stats; series=%d notes=%v", len(snap.Series), snap.Notes)
	}
	got := len(flapStats.Episodes)
	// Allow ±2 for boundary alignment / staleness.
	if got < expectedEpisodes-2 || got > expectedEpisodes+2 {
		t.Fatalf("episode count: got %d want ~%d (±2)", got, expectedEpisodes)
	}
	// Must not report never_fired for a dense flap with fine step.
	for _, f := range res.Findings {
		if f.AlertName == "E2EBackfillFlap" && f.Kind == analyze.KindNeverFired {
			t.Fatal("fine-step scan must not mark dense flap as never_fired")
		}
	}
	t.Logf("backfill verified: episodes=%d expected≈%d step=%s", got, expectedEpisodes, snap.Window.Step)
}

func writeFlapOpenMetrics(t *testing.T, path, alert string, start, end time.Time, on, off time.Duration) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "# TYPE ALERTS gauge\n")
	t0 := start
	phaseOn := true
	phaseEnd := start.Add(on)
	step := 15 * time.Second
	for t0.Before(end) {
		if !t0.Before(phaseEnd) {
			wasOn := phaseOn
			phaseOn = !phaseOn
			if phaseOn {
				phaseEnd = t0.Add(on)
			} else {
				phaseEnd = t0.Add(off)
			}
			// Emit a NaN at phase boundaries to mimic ALERTS stale markers.
			if wasOn {
				_, _ = fmt.Fprintf(f,
					`ALERTS{alertname="%s",alertstate="firing",severity="warning"} NaN %d`+"\n",
					alert, t0.Unix())
			}
		}
		if phaseOn {
			// promtool openmetrics backfill expects unix seconds (it scales to ms).
			_, _ = fmt.Fprintf(f,
				`ALERTS{alertname="%s",alertstate="firing",severity="warning"} 1 %d`+"\n",
				alert, t0.Unix())
		}
		t0 = t0.Add(step)
	}
	_, _ = fmt.Fprintf(f, "# EOF\n")
}

func mustAbs(t *testing.T, rel string) string {
	t.Helper()
	p, err := filepath.Abs(rel)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
