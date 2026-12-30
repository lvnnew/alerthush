package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/snapshot"
	"github.com/lvnnew/alerthush/internal/version"
)

func main() {
	end := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	start := end.Add(-14 * 24 * time.Hour)
	step := 5 * time.Minute

	groups := []prom.RuleGroup{
		{
			Name: "acme.api",
			File: "/etc/prometheus/rules/acme.yml",
			Rules: []prom.Rule{
				{
					Name: "AcmeAPIHighLatency", Type: "alerting", Duration: 0,
					Query:       `histogram_quantile(0.99, sum(rate(acme_http_request_duration_seconds_bucket[5m])) by (le, route)) > 0.8`,
					Labels:      map[string]string{"severity": "warning", "team": "acme-api"},
					Annotations: map[string]string{"summary": "Acme API p99 latency high"},
					Health:      "ok",
				},
				{
					Name: "AcmeAPIErrorBudgetBurn", Type: "alerting", Duration: 300,
					Query:       `acme_slo_burn_rate > 2`,
					Labels:      map[string]string{"severity": "critical", "team": "acme-api"},
					Annotations: map[string]string{"runbook_url": "https://runbooks.example.invalid/acme-burn"},
					Health:      "ok",
				},
			},
		},
		{
			Name: "northwind.storage",
			File: "/etc/prometheus/rules/northwind.yml",
			Rules: []prom.Rule{
				{
					Name: "NorthwindDiskFull", Type: "alerting", Duration: 60,
					Query:       `northwind_disk_used_ratio > 0.95`,
					Labels:      map[string]string{"severity": "critical"},
					Annotations: map[string]string{"summary": "disk full"},
					Health:      "ok",
				},
			},
		},
		{
			Name: "globex.kube",
			File: "/etc/prometheus/rules/globex.yml",
			Rules: []prom.Rule{
				{
					Name: "GlobexPodRestarts", Type: "alerting", Duration: 0,
					Query:  `increase(kube_pod_container_status_restarts_total{namespace="globex"}[15m]) > 0`,
					Labels: map[string]string{"team": "globex"},
					Health: "ok",
				},
				{
					Name: "GlobexMissingMetricProbe", Type: "alerting", Duration: 120,
					Query:       `globex_widget_queue_depth > 100`,
					Labels:      map[string]string{"severity": "warning"},
					Annotations: map[string]string{"runbook_url": "https://runbooks.example.invalid/globex-queue"},
					Health:      "ok",
				},
			},
		},
		{
			Name: "initech.certs",
			File: "/etc/prometheus/rules/initech.yml",
			Rules: []prom.Rule{
				{
					Name: "InitechCertificateExpiring", Type: "alerting", Duration: 3600,
					Query:       `initech_cert_expiry_seconds < 86400 * 14`,
					Labels:      map[string]string{"severity": "warning"},
					Annotations: map[string]string{"runbook_url": "https://runbooks.example.invalid/certs"},
					Health:      "ok",
				},
			},
		},
		{
			Name: "stark.compute",
			File: "/etc/prometheus/rules/stark.yml",
			Rules: []prom.Rule{
				{
					Name: "StarkIndustriesHighCPU", Type: "alerting", Duration: 120,
					Query:       `stark_node_cpu_usage > 0.9`,
					Labels:      map[string]string{"severity": "warning"},
					Annotations: map[string]string{"runbook_url": "https://runbooks.example.invalid/cpu"},
					Health:      "ok",
				},
			},
		},
		{
			Name: "umbrella.broken",
			File: "/etc/prometheus/rules/umbrella.yml",
			Rules: []prom.Rule{
				{
					Name: "UmbrellaSyntheticsFailing", Type: "alerting", Duration: 180,
					Query:       `umbrella_synthetic_success == 0`,
					Labels:      map[string]string{"severity": "critical"},
					Annotations: map[string]string{"runbook_url": "https://runbooks.example.invalid/synth"},
					Health:      "err", LastError: `parse error: unexpected identifier "umbrella_synthetic_succes"`,
				},
			},
		},
		{
			Name: "general.sentinel",
			File: "/etc/prometheus/rules/sentinel.yml",
			Rules: []prom.Rule{
				{
					Name: "Watchdog", Type: "alerting", Duration: 0,
					Query:  `vector(1)`,
					Labels: map[string]string{"severity": "none"},
					Health: "ok",
				},
			},
		},
	}

	var series []prom.Series

	// AcmeAPIHighLatency: flapping short episodes on two routes
	series = append(series, flapSeries("AcmeAPIHighLatency", map[string]string{"route": "/checkout", "service": "acme-api"}, start, end, step, 10*time.Minute, 30*time.Minute)...)
	series = append(series, flapSeries("AcmeAPIHighLatency", map[string]string{"route": "/search", "service": "acme-api"}, start, end, step, 10*time.Minute, 45*time.Minute)...)

	// AcmeAPIErrorBudgetBurn: occasional longer burns
	series = append(series, episodeSeries("AcmeAPIErrorBudgetBurn", map[string]string{"service": "acme-api"}, start, end, step, [][2]time.Duration{
		{2 * 24 * time.Hour, 45 * time.Minute},
		{5 * 24 * time.Hour, 30 * time.Minute},
		{9 * 24 * time.Hour, 70 * time.Minute},
	})...)

	// NorthwindDiskFull: always-on for most of window
	series = append(series, solidSeries("NorthwindDiskFull", map[string]string{"instance": "nw-db-01", "mount": "/var/lib/pg"}, start.Add(12*time.Hour), end, step)...)

	// GlobexPodRestarts: very noisy short flaps across pods
	for i := 1; i <= 6; i++ {
		pod := fmt.Sprintf("globex-web-%d", i)
		// on/off must be >= step so flaps produce samples
		series = append(series, flapSeries("GlobexPodRestarts", map[string]string{"pod": pod, "namespace": "globex"}, start, end, step, 5*time.Minute, 20*time.Minute)...)
	}

	// StarkIndustriesHighCPU: high cardinality (enough distinct sets for the detector)
	for i := 1; i <= 52; i++ {
		node := fmt.Sprintf("stark-node-%02d", i)
		series = append(series, episodeSeries("StarkIndustriesHighCPU", map[string]string{"instance": node, "cluster": "stark-prod"}, start, end, step, [][2]time.Duration{
			{time.Duration(i%10) * 24 * time.Hour, 20 * time.Minute},
		})...)
	}

	// Watchdog always firing (should be ignored by default)
	series = append(series, solidSeries("Watchdog", map[string]string{}, start, end, step)...)

	// Pending-only for Acme (pending never fired)
	series = append(series, pendingOnly("AcmeAPIHighLatency", map[string]string{"route": "/admin", "service": "acme-api"}, start.Add(3*24*time.Hour), step, 4*time.Minute)...)

	snap := &snapshot.Snapshot{
		SchemaVersion: snapshot.SchemaVersion,
		ToolVersion:   version.String(),
		CreatedAt:     end,
		Source: snapshot.SourceMeta{
			URL: "http://prometheus.demo.invalid:9090",
			BuildInfo: map[string]string{
				"version": "2.54.0",
			},
		},
		Window: snapshot.WindowMeta{
			Requested:      14 * 24 * time.Hour,
			Start:          start,
			End:            end,
			Step:           step,
			AvailableStart: start,
			HistoryShort:   false,
		},
		Rules:   groups,
		Series:  series,
		Missing: []string{"globex_widget_queue_depth"},
		Notes:   []string{"Demo dataset with invented service names only."},
	}

	out := filepath.Join("examples", "demo.json")
	if err := snap.Save(out); err != nil {
		panic(err)
	}
	embed := filepath.Join("internal", "snapshot", "embed", "demo.json")
	if err := snap.Save(embed); err != nil {
		panic(err)
	}
	fmt.Println("wrote", out, "and", embed)
}

func metric(alert, state string, labels map[string]string) map[string]string {
	m := map[string]string{"alertname": alert, "alertstate": state}
	for k, v := range labels {
		m[k] = v
	}
	return m
}

func solidSeries(alert string, labels map[string]string, start, end time.Time, step time.Duration) []prom.Series {
	var vals []prom.Sample
	for t := start; t.Before(end); t = t.Add(step) {
		vals = append(vals, prom.Sample{T: t, V: 1})
	}
	return []prom.Series{{Metric: metric(alert, "firing", labels), Values: vals}}
}

func flapSeries(alert string, labels map[string]string, start, end time.Time, step, on, off time.Duration) []prom.Series {
	var vals []prom.Sample
	t := start
	phaseOn := true
	phaseEnd := start.Add(on)
	for t.Before(end) {
		if !t.Before(phaseEnd) {
			phaseOn = !phaseOn
			if phaseOn {
				phaseEnd = t.Add(on)
			} else {
				phaseEnd = t.Add(off)
			}
		}
		if phaseOn {
			vals = append(vals, prom.Sample{T: t, V: 1})
		}
		t = t.Add(step)
	}
	return []prom.Series{{Metric: metric(alert, "firing", labels), Values: vals}}
}

func episodeSeries(alert string, labels map[string]string, start, end time.Time, step time.Duration, eps [][2]time.Duration) []prom.Series {
	var vals []prom.Sample
	for _, e := range eps {
		s := start.Add(e[0])
		en := s.Add(e[1])
		if en.After(end) {
			en = end
		}
		for t := s; t.Before(en); t = t.Add(step) {
			vals = append(vals, prom.Sample{T: t, V: 1})
		}
	}
	return []prom.Series{{Metric: metric(alert, "firing", labels), Values: vals}}
}

func pendingOnly(alert string, labels map[string]string, start time.Time, step, dur time.Duration) []prom.Series {
	var vals []prom.Sample
	for t := start; t.Before(start.Add(dur)); t = t.Add(step) {
		vals = append(vals, prom.Sample{T: t, V: 1})
	}
	return []prom.Series{{Metric: metric(alert, "pending", labels), Values: vals}}
}
