package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Default sentinel alerts ignored unless --include-sentinels.
var DefaultIgnoreAlertNames = []string{
	"Watchdog",
	"InfoInhibitor",
	"WatchdogDeadMansSwitch",
	"DeadMansSwitch",
}

// Thresholds control finding detection.
type Thresholds struct {
	// Flapping: min episode count, max median duration, and max median gap.
	FlapMinEpisodes int           `yaml:"flap_min_episodes" json:"flap_min_episodes"`
	FlapMaxMedian   time.Duration `yaml:"flap_max_median" json:"flap_max_median"`
	FlapMaxGap      time.Duration `yaml:"flap_max_gap" json:"flap_max_gap"`
	// AlwaysFiring: min share of window spent firing.
	AlwaysFiringShare float64 `yaml:"always_firing_share" json:"always_firing_share"`
	// ShortLived: max median episode duration.
	ShortLivedMedian time.Duration `yaml:"short_lived_median" json:"short_lived_median"`
	ShortLivedMinEps int           `yaml:"short_lived_min_episodes" json:"short_lived_min_episodes"`
	// Noisy: min share of all firing episodes across the cluster.
	NoisyEpisodeShare float64 `yaml:"noisy_episode_share" json:"noisy_episode_share"`
	// HighCardinality: min distinct label sets.
	HighCardinalityMin int `yaml:"high_cardinality_min" json:"high_cardinality_min"`
	// CoFire: min Jaccard similarity of firing timelines.
	CoFireMinOverlap float64 `yaml:"cofire_min_overlap" json:"cofire_min_overlap"`
	// SuggestFor: percentile of episode duration to use as suggested `for`.
	SuggestForPercentile float64 `yaml:"suggest_for_percentile" json:"suggest_for_percentile"`
}

// Defaults returns production-minded thresholds.
func Defaults() Thresholds {
	return Thresholds{
		FlapMinEpisodes:      8,
		FlapMaxMedian:        10 * time.Minute,
		FlapMaxGap:           30 * time.Minute,
		AlwaysFiringShare:    0.85,
		ShortLivedMedian:     5 * time.Minute,
		ShortLivedMinEps:     5,
		NoisyEpisodeShare:    0.25,
		HighCardinalityMin:   50,
		CoFireMinOverlap:     0.85,
		SuggestForPercentile: 0.75,
	}
}

// Config is the optional YAML analysis config.
type Config struct {
	IgnoreAlertNames  []string          `yaml:"ignore_alert_names" json:"ignore_alert_names"`
	IgnoreGroups      []string          `yaml:"ignore_groups" json:"ignore_groups"`
	IncludeSentinels  bool              `yaml:"include_sentinels" json:"include_sentinels"`
	Thresholds        Thresholds        `yaml:"thresholds" json:"thresholds"`
	SeverityOverrides map[string]string `yaml:"severity_overrides" json:"severity_overrides"`
}

// Load reads YAML config from path, merging with defaults.
func Load(path string) (*Config, error) {
	cfg := &Config{Thresholds: Defaults()}
	if path == "" {
		cfg.IgnoreAlertNames = append([]string{}, DefaultIgnoreAlertNames...)
		return cfg, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	base := Defaults()
	mergeThresholds(&cfg.Thresholds, base)
	if !cfg.IncludeSentinels && len(cfg.IgnoreAlertNames) == 0 {
		cfg.IgnoreAlertNames = append([]string{}, DefaultIgnoreAlertNames...)
	} else if !cfg.IncludeSentinels {
		cfg.IgnoreAlertNames = mergeUnique(cfg.IgnoreAlertNames, DefaultIgnoreAlertNames)
	}
	return cfg, nil
}

func mergeThresholds(t *Thresholds, base Thresholds) {
	if t.FlapMinEpisodes == 0 {
		t.FlapMinEpisodes = base.FlapMinEpisodes
	}
	if t.FlapMaxMedian == 0 {
		t.FlapMaxMedian = base.FlapMaxMedian
	}
	if t.FlapMaxGap == 0 {
		t.FlapMaxGap = base.FlapMaxGap
	}
	if t.AlwaysFiringShare == 0 {
		t.AlwaysFiringShare = base.AlwaysFiringShare
	}
	if t.ShortLivedMedian == 0 {
		t.ShortLivedMedian = base.ShortLivedMedian
	}
	if t.ShortLivedMinEps == 0 {
		t.ShortLivedMinEps = base.ShortLivedMinEps
	}
	if t.NoisyEpisodeShare == 0 {
		t.NoisyEpisodeShare = base.NoisyEpisodeShare
	}
	if t.HighCardinalityMin == 0 {
		t.HighCardinalityMin = base.HighCardinalityMin
	}
	if t.CoFireMinOverlap == 0 {
		t.CoFireMinOverlap = base.CoFireMinOverlap
	}
	if t.SuggestForPercentile == 0 {
		t.SuggestForPercentile = base.SuggestForPercentile
	}
}

func mergeUnique(a, b []string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, s := range append(append([]string{}, a...), b...) {
		k := strings.ToLower(s)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, s)
	}
	return out
}

// ShouldIgnoreAlert reports whether alertname is excluded.
func (c *Config) ShouldIgnoreAlert(name string) bool {
	for _, n := range c.IgnoreAlertNames {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// ShouldIgnoreGroup reports whether a rule group is excluded.
func (c *Config) ShouldIgnoreGroup(group string) bool {
	for _, g := range c.IgnoreGroups {
		if strings.EqualFold(g, group) {
			return true
		}
	}
	return false
}
