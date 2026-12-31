package prom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRulesFixturesPromVmalertThanos(t *testing.T) {
	cases := []struct {
		file      string
		wantKeep  float64
		wantFor   float64
		wantSnake bool // vmalert uses keep_firing_for
	}{
		{file: "prometheus_rules.json", wantKeep: 300, wantFor: 120},
		{file: "vmalert_rules.json", wantKeep: 300, wantFor: 120, wantSnake: true},
		{file: "thanos_ruler_rules.json", wantKeep: 300, wantFor: 120},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantSnake && !strings.Contains(string(raw), `"keep_firing_for"`) {
				t.Fatal("fixture missing snake_case keep_firing_for")
			}
			if !tc.wantSnake && !strings.Contains(string(raw), `"keepFiringFor"`) {
				t.Fatal("fixture missing camelCase keepFiringFor")
			}

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/rules" {
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write(raw)
			}))
			t.Cleanup(srv.Close)

			c, err := New(Options{URL: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			groups, warn, err := c.Rules(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range warn {
				if strings.Contains(w, "absent") {
					t.Fatalf("real fixture should not warn about absent fields: %s", w)
				}
			}
			if len(groups) != 1 || groups[0].Name != "capture.g1" {
				t.Fatalf("groups=%#v", groups)
			}
			if !groups[0].IntervalSet || groups[0].Interval != 30 {
				t.Fatalf("interval=%v set=%v", groups[0].Interval, groups[0].IntervalSet)
			}

			byName := map[string]Rule{}
			for _, r := range groups[0].Rules {
				byName[r.Name] = r
			}
			keep := byName["FreshHasKeep"]
			if !keep.KeepFiringSet || keep.KeepFiring != tc.wantKeep {
				t.Fatalf("FreshHasKeep keep=%v set=%v want %v", keep.KeepFiring, keep.KeepFiringSet, tc.wantKeep)
			}
			if !keep.DurationSet || keep.Duration != 0 {
				t.Fatalf("FreshHasKeep duration=%v set=%v", keep.Duration, keep.DurationSet)
			}
			if keep.Labels["severity"] != "warning" || keep.Labels["team"] != "qa" {
				t.Fatalf("labels=%v", keep.Labels)
			}

			both := byName["HasForAndKeep"]
			if !both.KeepFiringSet || both.KeepFiring != 180 {
				t.Fatalf("HasForAndKeep keep=%v", both.KeepFiring)
			}
			if !both.DurationSet || both.Duration != tc.wantFor {
				t.Fatalf("HasForAndKeep for=%v want %v", both.Duration, tc.wantFor)
			}

			al := FlattenAlerting(groups)
			if len(al) != 2 {
				t.Fatalf("alerting=%d", len(al))
			}
		})
	}
}

func TestRulesAcceptDurationStringsAndAliases(t *testing.T) {
	payload := map[string]any{
		"status": "success",
		"data": map[string]any{
			"groups": []map[string]any{
				{
					"name": "g", "file": "f.yml", "interval": "1m",
					"rules": []map[string]any{
						{
							"name": "A", "query": "up == 0", "type": "alerting",
							"for": "2m", "keep_firing_for": "5m",
							"labels": []map[string]string{
								{"name": "severity", "value": "page"},
							},
						},
					},
				},
			},
		},
	}
	body, _ := json.Marshal(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	c, _ := New(Options{URL: srv.URL})
	groups, warn, err := c.Rules(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(warn) != 0 {
		t.Fatalf("unexpected warnings: %v", warn)
	}
	g := groups[0]
	if g.Interval != 60 || !g.IntervalSet {
		t.Fatalf("interval=%v", g.Interval)
	}
	r := g.Rules[0]
	if r.Duration != 120 || !r.DurationSet {
		t.Fatalf("duration=%v set=%v", r.Duration, r.DurationSet)
	}
	if r.KeepFiring != 300 || !r.KeepFiringSet {
		t.Fatalf("keep=%v set=%v", r.KeepFiring, r.KeepFiringSet)
	}
	if r.Labels["severity"] != "page" {
		t.Fatalf("labels=%v", r.Labels)
	}
}

func TestRulesWarnWhenKeepAbsent(t *testing.T) {
	payload := map[string]any{
		"status": "success",
		"data": map[string]any{
			"groups": []map[string]any{
				{
					"name": "g", "file": "f.yml",
					// interval omitted on purpose
					"rules": []map[string]any{
						{
							"name": "NoKeep", "query": "up == 0", "type": "alerting",
							"duration": 60,
							// keep omitted
						},
					},
				},
			},
		},
	}
	body, _ := json.Marshal(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	c, _ := New(Options{URL: srv.URL})
	groups, warn, err := c.Rules(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if groups[0].Rules[0].KeepFiring != 0 || groups[0].Rules[0].KeepFiringSet {
		t.Fatalf("keep should be unset zero: %#v", groups[0].Rules[0])
	}
	joined := strings.Join(warn, "\n")
	if !strings.Contains(joined, "keep_firing_for/keepFiringFor absent") {
		t.Fatalf("expected keep-absent warning, got %v", warn)
	}
	if !strings.Contains(joined, "interval field absent") {
		t.Fatalf("expected interval-absent warning, got %v", warn)
	}
}

func TestParseSecondsJSON(t *testing.T) {
	cases := []struct {
		in   string
		want float64
	}{
		{`300`, 300},
		{`"5m"`, 300},
		{`"120s"`, 120},
		{`"90"`, 90},
		{`0`, 0},
	}
	for _, tc := range cases {
		got, err := parseSecondsJSON(json.RawMessage(tc.in))
		if err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.in, got, tc.want)
		}
	}
}
