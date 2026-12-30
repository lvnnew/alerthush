package patch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSuggestForFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.yml")
	raw := `groups:
- name: acme
  rules:
  - alert: AcmeAPIHighLatency
    expr: up == 0
    labels:
      severity: warning
`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := SuggestForFile(path, "AcmeAPIHighLatency", 15*time.Minute, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Unified, "+") || !strings.Contains(res.Unified, "for: 15m") {
		t.Fatalf("%s", res.Unified)
	}
}
