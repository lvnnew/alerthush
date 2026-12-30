package snapshot

import (
	"fmt"
	"time"

	"github.com/lvnnew/alerthush/internal/prom"
	"github.com/lvnnew/alerthush/internal/version"
)

// LoadDemo returns a deterministic synthetic snapshot (invented names only).
// Generated in-process — no multi-megabyte checked-in JSON.
func LoadDemo() (*Snapshot, error) {
	return GenerateDemo(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)), nil
}

// DemoPath is the optional on-disk examples path (may be absent).
func DemoPath() string { return "examples/demo.json" }

// GenerateDemo builds a realistic compact demo around end.
func GenerateDemo(end time.Time) *Snapshot {
	start := end.Add(-7 * 24 * time.Hour)
	step := 2 * time.Minute

	groups := demoRules()
	var series []prom.Series
	rng := newDemoRNG(0xA1E27F11)

	// Mixed durations on /checkout: many short spikes + some long pages.
	// Raising `for` to ~5m drops the shorts and keeps the longs.
	series = append(series, mixedLatency("AcmeAPIHighLatency", map[string]string{"route": "/checkout", "service": "acme-api"}, start, end, step, rng, 1*time.Minute)...)
	// Sibling route: fewer, longer, irregular episodes (not flapping).
	series = append(series, irregular("AcmeAPIHighLatency", map[string]string{"route": "/search", "service": "acme-api"}, start.Add(45*time.Minute), end, step, rng, 8*time.Minute, 22*time.Minute, 3*time.Hour, 7*time.Hour)...)

	// Frequent but not flapping: ~10m episodes with 1.5–3h gaps.
	series = append(series, irregular("GlobexBatchLag", map[string]string{"job": "globex-batch"}, start, end, step, rng, 8*time.Minute, 14*time.Minute, 90*time.Minute, 3*time.Hour)...)

	// Always-on (single long episode; sample at window step so merge stays contiguous).
	series = append(series, solid("NorthwindDiskFull", map[string]string{"instance": "nw-db-01", "mount": "/data"}, start.Add(6*time.Hour), end, step)...)

	// Per-pod bursts with short recoveries: keep_firing_for merges WITHIN a pod.
	// Cross-pod gaps must not be treated as recoveries of a single series.
	for i := 1; i <= 3; i++ {
		series = append(series, bursty("GlobexPodRestarts", map[string]string{"pod": fmt.Sprintf("globex-web-%d", i), "namespace": "globex"}, start.Add(time.Duration(i)*37*time.Minute), end, step, rng)...)
	}

	// Occasional burns.
	series = append(series, episodes("AcmeAPIErrorBudgetBurn", map[string]string{"service": "acme-api"}, start, end, step, [][2]time.Duration{
		{2*24*time.Hour + 3*time.Hour, 45 * time.Minute},
		{5*24*time.Hour + 11*time.Hour, 30 * time.Minute},
		{6*24*time.Hour + 2*time.Hour, 70 * time.Minute},
	})...)

	// High cardinality (52 nodes, one short episode each, all inside the 7d window).
	for i := 1; i <= 52; i++ {
		off := time.Duration(i%6)*24*time.Hour + time.Duration((i*3)%20)*time.Hour
		dur := time.Duration(8+(i%11)) * time.Minute
		series = append(series, episodes("StarkIndustriesHighCPU", map[string]string{"instance": fmt.Sprintf("stark-node-%02d", i), "cluster": "stark-prod"}, start, end, step, [][2]time.Duration{
			{off, dur},
		})...)
	}

	// Varied day/night pattern for InitechQueueDepth.
	series = append(series, dayNight("InitechQueueDepth", map[string]string{"queue": "orders"}, start, end, step)...)

	// Short-lived spikes with mixed lengths so `for` can drop the shortest.
	series = append(series, mixedLatency("UmbrellaProbeLatency", map[string]string{"probe": "eu-west"}, start, end, step, rng, 0)...)

	// Pending never fired (0 firing episodes — must not appear as a top offender).
	series = append(series, pendingOnly("AcmeAPIHighLatency", map[string]string{"route": "/admin", "service": "acme-api"}, start.Add(3*24*time.Hour), step, 4*time.Minute)...)

	// Watchdog (ignored by default) — sparse always-on markers.
	series = append(series, solid("Watchdog", map[string]string{}, start, end, 6*time.Hour)...)

	// Quieter alerts with sparse, varied episodes for non-flat sparklines.
	quiet := []string{
		"SoylentCacheMiss", "HooliReplicaLag", "MassiveDynamicTLS", "VandelayImportFail", "BluthBananaTimeout",
		"WonkaPipelineStall", "InitechCertificateExpiring", "UmbrellaSyntheticsFailing",
		"AcmeCheckoutTimeout", "GlobexCronSkew", "NorthwindReplicaLag", "StarkDiskPressure",
		"UmbrellaDNSFail", "SoylentQueueP95", "HooliGateError", "VandelayExportLag",
		"BluthStandbyDown", "WonkaTempSpike", "InitechVPNFlap", "MassiveDynamicQuota",
	}
	for i, name := range quiet {
		series = append(series, episodes(name, map[string]string{"env": "prod"}, start, end, step, [][2]time.Duration{
			{time.Duration((i%5)+1) * 24 * time.Hour, time.Duration(8+i%7) * time.Minute},
			{time.Duration((i%5)+1)*24*time.Hour + time.Duration(6+i%9)*time.Hour, time.Duration(4+i%5) * time.Minute},
			{time.Duration((i%3)+3) * 36 * time.Hour, time.Duration(12+i%4) * time.Minute},
		})...)
	}

	return &Snapshot{
		SchemaVersion: SchemaVersion,
		ToolVersion:   version.String(),
		CreatedAt:     end,
		Source: SourceMeta{
			URL:       "http://prometheus.demo.invalid:9090",
			BuildInfo: map[string]string{"version": "3.3.1"},
		},
		Window: WindowMeta{
			Requested:      7 * 24 * time.Hour,
			Start:          start,
			End:            end,
			Step:           step,
			AvailableStart: start,
			HistoryShort:   false,
		},
		Rules:   groups,
		Series:  series,
		Missing: []string{"globex_widget_queue_depth"},
		Notes:   []string{"Demo dataset generated in-process with invented service names only."},
	}
}

func demoRules() []prom.RuleGroup {
	mk := func(name, group, file, expr string, forSec float64, labels, ann map[string]string, health, lastErr string) prom.Rule {
		return prom.Rule{
			Name: name, Type: "alerting", Duration: forSec, Query: expr,
			Labels: labels, Annotations: ann, Health: health, LastError: lastErr,
		}
	}
	return []prom.RuleGroup{
		{Name: "acme.api", File: "/etc/prometheus/rules/acme.yml", Interval: 30, Rules: []prom.Rule{
			mk("AcmeAPIHighLatency", "", "", `histogram_quantile(0.99, sum(rate(acme_http_request_duration_seconds_bucket[5m])) by (le, route)) > 0.8`, 60,
				map[string]string{"severity": "warning", "team": "acme-api"}, map[string]string{"summary": "Acme API p99 latency high"}, "ok", ""),
			mk("AcmeAPIErrorBudgetBurn", "", "", `acme_slo_burn_rate > 2`, 300,
				map[string]string{"severity": "critical", "team": "acme-api"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/acme-burn"}, "ok", ""),
		}},
		{Name: "northwind.storage", File: "/etc/prometheus/rules/northwind.yml", Interval: 30, Rules: []prom.Rule{
			mk("NorthwindDiskFull", "", "", `northwind_disk_used_ratio > 0.95`, 60,
				map[string]string{"severity": "critical"}, map[string]string{"summary": "disk full"}, "ok", ""),
		}},
		{Name: "globex.kube", File: "/etc/prometheus/rules/globex.yml", Interval: 30, Rules: []prom.Rule{
			mk("GlobexPodRestarts", "", "", `increase(kube_pod_container_status_restarts_total{namespace="globex"}[15m]) > 0`, 0,
				map[string]string{"team": "globex"}, nil, "ok", ""),
			mk("GlobexBatchLag", "", "", `globex_batch_lag_seconds > 120`, 60,
				map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/batch"}, "ok", ""),
			mk("GlobexMissingMetricProbe", "", "", `globex_widget_queue_depth > 100`, 120,
				map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/globex-queue"}, "ok", ""),
		}},
		{Name: "initech.certs", File: "/etc/prometheus/rules/initech.yml", Interval: 60, Rules: []prom.Rule{
			mk("InitechCertificateExpiring", "", "", `initech_cert_expiry_seconds < 86400 * 14`, 3600,
				map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/certs"}, "ok", ""),
			mk("InitechQueueDepth", "", "", `initech_queue_depth > 500`, 120,
				map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/queue"}, "ok", ""),
		}},
		{Name: "stark.compute", File: "/etc/prometheus/rules/stark.yml", Interval: 30, Rules: []prom.Rule{
			mk("StarkIndustriesHighCPU", "", "", `stark_node_cpu_usage > 0.9`, 120,
				map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/cpu"}, "ok", ""),
		}},
		{Name: "umbrella.broken", File: "/etc/prometheus/rules/umbrella.yml", Interval: 30, Rules: []prom.Rule{
			mk("UmbrellaSyntheticsFailing", "", "", `umbrella_synthetic_success == 0`, 180,
				map[string]string{"severity": "critical"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/synth"}, "err",
				`parse error: unexpected identifier "umbrella_synthetic_succes"`),
			mk("UmbrellaProbeLatency", "", "", `umbrella_probe_duration_seconds > 2`, 0,
				map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/probe"}, "ok", ""),
		}},
		{Name: "misc.apps", File: "/etc/prometheus/rules/misc.yml", Interval: 30, Rules: []prom.Rule{
			mk("SoylentCacheMiss", "", "", `soylent_cache_miss_ratio > 0.2`, 180, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("HooliReplicaLag", "", "", `hooli_replica_lag_seconds > 30`, 120, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("MassiveDynamicTLS", "", "", `massive_tls_handshake_errors > 5`, 300, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("VandelayImportFail", "", "", `vandelay_import_failures > 0`, 60, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("BluthBananaTimeout", "", "", `bluth_banana_stand_timeouts > 3`, 120, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("WonkaPipelineStall", "", "", `wonka_pipeline_stall_seconds > 600`, 300, map[string]string{"severity": "critical"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("AcmeCheckoutTimeout", "", "", `acme_checkout_timeouts > 5`, 120, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("GlobexCronSkew", "", "", `globex_cron_skew_seconds > 30`, 180, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("NorthwindReplicaLag", "", "", `northwind_replica_lag_seconds > 10`, 120, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("StarkDiskPressure", "", "", `stark_disk_pressure == 1`, 300, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("UmbrellaDNSFail", "", "", `umbrella_dns_failures > 3`, 60, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("SoylentQueueP95", "", "", `soylent_queue_p95_seconds > 2`, 180, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("HooliGateError", "", "", `hooli_gate_errors > 10`, 120, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("VandelayExportLag", "", "", `vandelay_export_lag_seconds > 60`, 300, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("BluthStandbyDown", "", "", `bluth_standby_up == 0`, 120, map[string]string{"severity": "critical"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("WonkaTempSpike", "", "", `wonka_temp_celsius > 80`, 60, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("InitechVPNFlap", "", "", `initech_vpn_flaps > 0`, 0, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("MassiveDynamicQuota", "", "", `massive_quota_usage_ratio > 0.9`, 600, map[string]string{"severity": "warning"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/x"}, "ok", ""),
			mk("StarkIndustriesHighCPU", "", "", `stark_node_cpu_usage{cluster="stark-dr"} > 0.95`, 180,
				map[string]string{"severity": "critical", "cluster": "stark-dr"}, map[string]string{"runbook_url": "https://runbooks.example.invalid/cpu-dr"}, "ok", ""),
		}},
		{Name: "general.sentinel", File: "/etc/prometheus/rules/sentinel.yml", Interval: 30, Rules: []prom.Rule{
			mk("Watchdog", "", "", `vector(1)`, 0, map[string]string{"severity": "none"}, nil, "ok", ""),
		}},
	}
}

func metric(alert, state string, labels map[string]string) map[string]string {
	m := map[string]string{"alertname": alert, "alertstate": state}
	for k, v := range labels {
		m[k] = v
	}
	return m
}

func solid(alert string, labels map[string]string, start, end time.Time, step time.Duration) []prom.Series {
	var vals []prom.Sample
	for t := start; t.Before(end); t = t.Add(step) {
		vals = append(vals, prom.Sample{T: t, V: 1})
	}
	return []prom.Series{{Metric: metric(alert, "firing", labels), Values: vals}}
}

type demoRNG struct{ s uint64 }

func newDemoRNG(seed uint64) *demoRNG { return &demoRNG{s: seed} }

func (r *demoRNG) next() uint64 {
	r.s = r.s*6364136223846793005 + 1442695040888963407
	return r.s
}

func (r *demoRNG) dur(min, max time.Duration) time.Duration {
	if max <= min {
		return min
	}
	span := uint64(max - min)
	return min + time.Duration(r.next()%span)
}

func (r *demoRNG) chance(pct int) bool {
	return int(r.next()%100) < pct
}

func mixedLatency(alert string, labels map[string]string, start, end time.Time, step time.Duration, rng *demoRNG, pendingFor time.Duration) []prom.Series {
	var fire, pend []prom.Sample
	t := start.Add(rng.dur(10*time.Minute, 80*time.Minute))
	for t.Before(end) {
		var on time.Duration
		if rng.chance(35) {
			on = rng.dur(16*time.Minute, 42*time.Minute) // survives a 5–10m for
		} else {
			on = rng.dur(2*time.Minute, 4*time.Minute+step) // dropped by ~5m for
		}
		if pendingFor > 0 {
			for p := t; p.Before(t.Add(pendingFor)) && p.Before(end); p = p.Add(step) {
				pend = append(pend, prom.Sample{T: p, V: 1})
			}
			t = t.Add(pendingFor)
		}
		en := t.Add(on)
		if en.After(end) {
			en = end
		}
		for s := t; s.Before(en); s = s.Add(step) {
			fire = append(fire, prom.Sample{T: s, V: 1})
		}
		t = en.Add(rng.dur(50*time.Minute, 4*time.Hour))
	}
	out := []prom.Series{{Metric: metric(alert, "firing", labels), Values: fire}}
	if len(pend) > 0 {
		out = append(out, prom.Series{Metric: metric(alert, "pending", labels), Values: pend})
	}
	return out
}

func irregular(alert string, labels map[string]string, start, end time.Time, step time.Duration, rng *demoRNG, onMin, onMax, offMin, offMax time.Duration) []prom.Series {
	var vals []prom.Sample
	t := start.Add(rng.dur(0, offMin))
	for t.Before(end) {
		on := rng.dur(onMin, onMax)
		en := t.Add(on)
		if en.After(end) {
			en = end
		}
		for s := t; s.Before(en); s = s.Add(step) {
			vals = append(vals, prom.Sample{T: s, V: 1})
		}
		t = en.Add(rng.dur(offMin, offMax))
	}
	return []prom.Series{{Metric: metric(alert, "firing", labels), Values: vals}}
}

func bursty(alert string, labels map[string]string, start, end time.Time, step time.Duration, rng *demoRNG) []prom.Series {
	var vals []prom.Sample
	t := start
	for t.Before(end) {
		n := 3 + int(rng.next()%3) // 3–5 fires in a burst
		for i := 0; i < n && t.Before(end); i++ {
			on := rng.dur(4*time.Minute, 8*time.Minute)
			en := t.Add(on)
			if en.After(end) {
				en = end
			}
			for s := t; s.Before(en); s = s.Add(step) {
				vals = append(vals, prom.Sample{T: s, V: 1})
			}
			if i < n-1 {
				// Longer than 2× demo step (4m) so sampling does not glue the burst,
				// short enough that keep_firing_for can merge within the pod.
				t = en.Add(rng.dur(6*time.Minute, 10*time.Minute))
			} else {
				t = en.Add(rng.dur(5*time.Hour, 9*time.Hour))
			}
		}
	}
	return []prom.Series{{Metric: metric(alert, "firing", labels), Values: vals}}
}

func episodes(alert string, labels map[string]string, start, end time.Time, step time.Duration, eps [][2]time.Duration) []prom.Series {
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

func dayNight(alert string, labels map[string]string, start, end time.Time, step time.Duration) []prom.Series {
	var vals []prom.Sample
	// Fire in multi-hour daytime blocks so sparklines vary without micro-flapping.
	for t := start; t.Before(end); t = t.Add(step) {
		h := t.UTC().Hour()
		if h >= 9 && h < 17 && (t.UTC().Weekday() != time.Saturday && t.UTC().Weekday() != time.Sunday) {
			// Skip some afternoons for non-flat daily spark.
			if (t.UTC().YearDay()+h)%5 == 0 {
				continue
			}
			vals = append(vals, prom.Sample{T: t, V: 1})
		}
	}
	return []prom.Series{{Metric: metric(alert, "firing", labels), Values: vals}}
}
