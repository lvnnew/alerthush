package prom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestQueryRangeChunksAndMerges(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		start := r.URL.Query().Get("start")
		_ = start
		payload := map[string]any{
			"status": "success",
			"data": map[string]any{
				"resultType": "matrix",
				"result": []map[string]any{
					{
						"metric": map[string]string{"alertname": "A", "alertstate": "firing"},
						"values": [][]any{
							{float64(time.Now().Add(-time.Hour).Unix()), "1"},
							{float64(time.Now().Unix()), "1"},
						},
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()

	c, err := New(Options{URL: srv.URL, Gentle: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now()
	start := end.Add(-24 * time.Hour)
	series, _, err := c.QueryRange(context.Background(), "ALERTS", start, end, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if hits < 2 {
		t.Fatalf("expected chunked requests, hits=%d", hits)
	}
	if len(series) != 1 {
		t.Fatalf("series=%d", len(series))
	}
}

func TestSuggestStep(t *testing.T) {
	if SuggestStep(time.Hour, 0) != 15*time.Second {
		t.Fatal("short window")
	}
	if SuggestStep(14*24*time.Hour, 15*time.Second) != 15*time.Second {
		t.Fatalf("14d with 15s eval: %s", SuggestStep(14*24*time.Hour, 15*time.Second))
	}
	if SuggestStep(14*24*time.Hour, time.Minute) != time.Minute {
		t.Fatal("14d with 1m eval")
	}
}

func TestRulesDecode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "success",
			"data": map[string]any{
				"groups": []map[string]any{
					{
						"name": "g", "file": "f", "interval": 15,
						"rules": []map[string]any{
							{"name": "A", "query": "up == 0", "type": "alerting", "duration": 60, "health": "ok"},
							{"name": "R", "query": "up", "type": "recording"},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()
	c, _ := New(Options{URL: srv.URL})
	groups, _, err := c.Rules(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	al := FlattenAlerting(groups)
	if len(al) != 1 || al[0].Rule.Name != "A" {
		t.Fatalf("%#v", al)
	}
}
