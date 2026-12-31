package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/config"
	"github.com/lvnnew/alerthush/internal/output"
	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func loadConfig() (*config.Config, error) {
	return config.Load(flagConfig)
}

func resolveSnapshotPath() string {
	if flagSnapshot != "" {
		return flagSnapshot
	}
	return os.Getenv("ALERTHUSH_SNAPSHOT")
}

func resolveURL() string {
	if flagURL != "" {
		return flagURL
	}
	return firstEnv("ALERTHUSH_URL", "PROMETHEUS_URL")
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func loadSnapshot() (*snapshot.Snapshot, error) {
	if flagDemo {
		return snapshot.LoadDemo()
	}
	path := resolveSnapshotPath()
	if path != "" {
		return snapshot.Load(path)
	}
	url := resolveURL()
	if url == "" {
		return nil, fmt.Errorf("provide --snapshot/-s or --url (or ALERTHUSH_SNAPSHOT / ALERTHUSH_URL)")
	}
	return snapshot.Scan(cmdContext(), snapshot.ScanOptions{
		URL:    url,
		Window: 14 * 24 * time.Hour,
		Auth:   prom.FromEnv(),
	})
}

func outOpts() output.Options {
	return output.Options{
		Format:  output.Format(strings.ToLower(flagFormat)),
		NoColor: flagNoColor,
		Wide:    flagWide,
		Writer:  os.Stdout,
	}
}

func validateEnumFlags() error {
	format := strings.ToLower(strings.TrimSpace(flagFormat))
	switch format {
	case "", "auto", "compact", "table", "json", "csv", "markdown":
		// ok
	default:
		return fmt.Errorf("invalid --format %q (want auto|compact|table|json|csv|markdown)", flagFormat)
	}
	if flagFailOn != "" {
		if _, err := analyze.ParseSeverity(flagFailOn); err != nil {
			return fmt.Errorf("invalid --fail-on %q (want critical|high|medium|low|info)", flagFailOn)
		}
	}
	return nil
}

func maybeFailOn(findings []analyze.Finding) error {
	if flagFailOn == "" {
		return nil
	}
	sev, err := analyze.ParseSeverity(flagFailOn)
	if err != nil {
		return err
	}
	if analyze.FailOn(findings, sev) {
		return &ExitCodeError{
			Code: 2,
			Msg:  fmt.Sprintf("fail-on %s: findings at or above threshold", sev),
		}
	}
	return nil
}

func parseWindow(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 14 * 24 * time.Hour, nil
	}
	// Support Nd / Nh style beyond Go's ParseDuration dayless limit.
	if strings.HasSuffix(s, "d") {
		var days float64
		if _, err := fmt.Sscanf(s, "%fd", &days); err == nil {
			return time.Duration(days * 24 * float64(time.Hour)), nil
		}
	}
	if strings.HasSuffix(s, "w") {
		var weeks float64
		if _, err := fmt.Sscanf(s, "%fw", &weeks); err == nil {
			return time.Duration(weeks * 7 * 24 * float64(time.Hour)), nil
		}
	}
	return time.ParseDuration(s)
}

func cmdContext() context.Context {
	return context.Background()
}
