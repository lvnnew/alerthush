package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadDefaultsIgnoreSentinels(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ShouldIgnoreAlert("Watchdog") {
		t.Fatal("Watchdog")
	}
	if !cfg.ShouldIgnoreAlert("InfoInhibitor") {
		t.Fatal("InfoInhibitor")
	}
	if cfg.Thresholds.FlapMinEpisodes == 0 {
		t.Fatal("thresholds")
	}
}

func TestLoadYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.yaml")
	raw := `
ignore_alert_names: [CustomIgnore]
thresholds:
  flap_min_episodes: 3
  flap_max_median: 2m
`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ShouldIgnoreAlert("CustomIgnore") {
		t.Fatal("custom")
	}
	if !cfg.ShouldIgnoreAlert("Watchdog") {
		t.Fatal("still ignore watchdog")
	}
	if cfg.Thresholds.FlapMinEpisodes != 3 {
		t.Fatal(cfg.Thresholds.FlapMinEpisodes)
	}
	if cfg.Thresholds.FlapMaxMedian != 2*time.Minute {
		t.Fatal(cfg.Thresholds.FlapMaxMedian)
	}
}
