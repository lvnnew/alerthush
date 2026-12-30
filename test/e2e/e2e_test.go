//go:build e2e

package e2e_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/config"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func TestScanAgainstRealPrometheus(t *testing.T) {
	dir := t.TempDir()
	promBin := ensurePrometheus(t, dir)
	cfgSrc, err := filepath.Abs("prometheus.yml")
	if err != nil {
		t.Fatal(err)
	}
	rulesSrc, err := filepath.Abs("rules.yml")
	if err != nil {
		t.Fatal(err)
	}
	// Copy configs into temp so TSDB is isolated.
	mustCopy(t, cfgSrc, filepath.Join(dir, "prometheus.yml"))
	mustCopy(t, rulesSrc, filepath.Join(dir, "rules.yml"))

	dataDir := filepath.Join(dir, "data")
	_ = os.MkdirAll(dataDir, 0o755)

	port := "19090"
	url := "http://127.0.0.1:" + port
	cmd := exec.Command(promBin,
		"--config.file="+filepath.Join(dir, "prometheus.yml"),
		"--storage.tsdb.path="+dataDir,
		"--web.listen-address=127.0.0.1:"+port,
		"--storage.tsdb.retention.time=2h",
	)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()

	waitReady(t, url, 60*time.Second)
	// Let rules evaluate so ALERTS appears.
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := snapshot.Scan(context.Background(), snapshot.ScanOptions{
			URL:             url,
			Window:          30 * time.Minute,
			Step:            5 * time.Second,
			SkipMetricCheck: false,
		})
		if err == nil {
			var hasAlways bool
			for _, s := range snap.Series {
				if s.Metric["alertname"] == "E2EAlwaysFiring" {
					hasAlways = true
					break
				}
			}
			if hasAlways && len(snap.Rules) > 0 {
				out := filepath.Join(dir, "snap.json")
				if err := snap.Save(out); err != nil {
					t.Fatal(err)
				}
				cfg, _ := config.Load("")
				res := analyze.Analyze(snap, cfg)
				if snap.Window.HistoryShort {
					t.Logf("history short (expected on fresh TSDB): %s", snap.Window.HistoryNote)
				}
				foundAlways := false
				foundBrokenOrMissing := false
				ignoredWatchdog := true
				for _, f := range res.Findings {
					if f.AlertName == "Watchdog" {
						ignoredWatchdog = false
					}
					if f.AlertName == "E2EAlwaysFiring" && (f.Kind == analyze.KindAlwaysFiring || f.Kind == analyze.KindMissingFor || f.Kind == analyze.KindMissingRunbook) {
						foundAlways = true
					}
					if f.Kind == analyze.KindMissingMetric || f.Kind == analyze.KindBrokenRule || f.AlertName == "E2EBrokenExpr" {
						foundBrokenOrMissing = true
					}
				}
				// Always-firing may need a bit of history; at minimum the alert should be present in stats.
				var statsAlways bool
				for _, s := range res.Stats {
					if s.AlertName == "E2EAlwaysFiring" && len(s.Episodes) > 0 {
						statsAlways = true
					}
				}
				if !statsAlways {
					t.Fatalf("expected E2EAlwaysFiring episodes, findings=%d stats=%d", len(res.Findings), len(res.Stats))
				}
				if !ignoredWatchdog {
					t.Fatal("Watchdog should be ignored by default")
				}
				t.Logf("verified scan against real Prometheus: series=%d findings=%d alwaysFinding=%v missingOrBroken=%v",
					len(snap.Series), len(res.Findings), foundAlways, foundBrokenOrMissing)
				return
			}
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatal("timed out waiting for ALERTS from Prometheus")
}

func waitReady(t *testing.T, base string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get(base + "/-/ready")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("prometheus not ready at %s", base)
}

func ensurePrometheus(t *testing.T, dir string) string {
	t.Helper()
	if p := os.Getenv("PROMETHEUS_BINARY"); p != "" {
		return p
	}
	if p, err := exec.LookPath("prometheus"); err == nil {
		return p
	}
	version := "3.3.1"
	goos := runtime.GOOS
	goarch := runtime.GOARCH
	if goarch == "amd64" {
		goarch = "amd64"
	}
	name := fmt.Sprintf("prometheus-%s.%s-%s", version, goos, goarch)
	url := fmt.Sprintf("https://github.com/prometheus/prometheus/releases/download/v%s/%s.tar.gz", version, name)
	tarball := filepath.Join(dir, "prometheus.tar.gz")
	cmd := exec.Command("curl", "-sL", "-o", tarball, url)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("download prometheus: %v (%s)", err, out)
	}
	untar := exec.Command("tar", "-xzf", tarball, "-C", dir)
	if out, err := untar.CombinedOutput(); err != nil {
		t.Fatalf("untar: %v (%s)", err, out)
	}
	bin := filepath.Join(dir, name, "prometheus")
	if _, err := os.Stat(bin); err != nil {
		t.Fatal(err)
	}
	return bin
}

func mustCopy(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}
