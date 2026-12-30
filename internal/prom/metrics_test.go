package prom

import (
	"strings"
	"testing"
)

func TestExtractMetricSelectorsSkipsLabelsAndAbsent(t *testing.T) {
	q := `sum by (namespace, job, le) (rate(http_requests_total{job="api"}[5m])) > 0`
	names, err := ExtractMetricSelectors(q)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if n == "namespace" || n == "job" || n == "le" || n == "sum" || n == "rate" {
			t.Fatalf("label/func treated as metric: %v", names)
		}
	}
	if len(names) != 1 || names[0] != "http_requests_total" {
		t.Fatalf("got %v", names)
	}
}

func TestExtractSkipsAbsentAndVectorFallback(t *testing.T) {
	q := `absent(my_missing_metric) or vector(0)`
	names, err := ExtractMetricSelectors(q)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if n == "my_missing_metric" {
			t.Fatalf("absent() arg should be skipped: %v", names)
		}
	}

	q2 := `kube_node_info or on() vector(0)`
	names2, err := ExtractMetricSelectors(q2)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(names2, ",")
	if !strings.Contains(joined, "kube_node_info") {
		t.Fatalf("expected kube_node_info in %v", names2)
	}
}

func TestRedactURL(t *testing.T) {
	got := RedactURL("https://user:s3cret@prom.example:9090/prometheus")
	if strings.Contains(got, "s3cret") || strings.Contains(got, "user:") {
		t.Fatalf("credentials leaked: %s", got)
	}
	if !strings.Contains(got, "prom.example:9090/prometheus") {
		t.Fatalf("host lost: %s", got)
	}
}
