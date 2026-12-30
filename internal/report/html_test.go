package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/lvnnew/alerthush/internal/analyze"
	"github.com/lvnnew/alerthush/internal/snapshot"
)

func TestWriteHTMLContainsDashboard(t *testing.T) {
	snap := &snapshot.Snapshot{
		Source: snapshot.SourceMeta{URL: "http://prom.example"},
		Window: snapshot.WindowMeta{Start: time.Now().Add(-time.Hour), End: time.Now(), Requested: time.Hour},
	}
	res := &analyze.Result{
		Stats: []analyze.AlertStats{{
			AlertName:  "AcmeAPIHighLatency",
			Episodes:   []analyze.Episode{{Start: time.Now().Add(-10 * time.Minute), End: time.Now()}},
			DailySpark: []float64{0.1, 0.2, 0.5},
		}},
		Findings: []analyze.Finding{{
			ID: "flapping:AcmeAPIHighLatency", Kind: analyze.KindFlapping, Severity: analyze.SeverityHigh,
			AlertName: "AcmeAPIHighLatency", Title: "Flapping", Evidence: "many episodes", Fix: "add for",
		}},
		ApproxNote: "approx",
	}
	data := Build(snap, res, "test")
	var buf bytes.Buffer
	if err := WriteHTML(&buf, data); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	for _, want := range []string{"ALERTHUSH", "AcmeAPIHighLatency", "data-theme", "Findings", "Theme", "Episode timeline", "footer", "noise_reduction"} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q", want)
		}
	}
}
