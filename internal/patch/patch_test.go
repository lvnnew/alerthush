package patch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSuggestForFilePreservesCommentAndNeighbor(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.yml")
	raw := `groups:
  - name: acme
    rules:
      - alert: AcmeAPIHighLatency
        expr: up == 0
        for: 5m # keep this comment context
        labels:
          severity: warning
      - alert: OtherAlert
        expr: vector(1)
        for: 1m
`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := SuggestForFile(path, "AcmeAPIHighLatency", 15*time.Minute, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Unified, "@@ -") {
		t.Fatalf("invalid hunk header: %s", res.Unified)
	}
	if strings.Contains(res.Unified, "@@ alert") {
		t.Fatal("fake @@ alert hunk")
	}
	if !strings.Contains(res.Unified, "+") || !strings.Contains(res.Unified, "15m") {
		t.Fatalf("%s", res.Unified)
	}
	if !strings.Contains(res.Unified, "# keep this comment context") {
		t.Fatalf("comment not preserved in diff:\n%s", res.Unified)
	}
	// Apply via git in a mini repo.
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	run("git", "init")
	run("git", "add", "rules.yml")
	run("git", "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-m", "init")
	diffPath := filepath.Join(dir, "p.diff")
	if err := os.WriteFile(diffPath, []byte(res.Unified), 0o644); err != nil {
		t.Fatal(err)
	}
	run("git", "apply", "p.diff")
	patched, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(patched)
	if !strings.Contains(s, "for: 15m # keep this comment context") {
		t.Fatalf("expected updated for with comment:\n%s", s)
	}
	if !strings.Contains(s, "OtherAlert") || !strings.Contains(s, "for: 1m") {
		t.Fatalf("neighbor alert rewritten:\n%s", s)
	}
	// Indentation should not have ballooned.
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, "alert: OtherAlert") {
			leading := len(line) - len(strings.TrimLeft(line, " "))
			if leading > 8 {
				t.Fatalf("extra indentation on OtherAlert: %q", line)
			}
		}
	}
}

func TestPrometheusRuleQuotedNameAndGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pr.yml")
	raw := `apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: demo
spec:
  groups:
    - name: g
      rules:
        - alert: "QuotedAlert"
          expr: up == 0
    - name: other
      rules:
        - alert: "QuotedAlert"
          expr: up == 1
          for: 2m
`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := SuggestForFileOpts(path, "QuotedAlert", 10*time.Minute, 2*time.Minute, Options{Group: "g"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Unified, "for:") {
		t.Fatal(res.Unified)
	}
	// other group must keep for: 2m unchanged in the minus/context sense — patched file check:
	updated, err := applyInPlace([]byte(raw), "QuotedAlert", "g", 10*time.Minute, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	s := string(updated)
	if !strings.Contains(s, "for: 10m") {
		t.Fatalf("%s", s)
	}
	if !strings.Contains(s, "keep_firing_for: 2m") {
		t.Fatalf("%s", s)
	}
	// Group "other" keeps its original for.
	if !strings.Contains(s, "expr: up == 1\n          for: 2m") && !strings.Contains(s, "expr: up == 1\r\n          for: 2m") {
		// Allow flexible whitespace.
		if !strings.Contains(s, "up == 1") || !strings.Contains(s, "for: 2m") {
			t.Fatalf("other group for lost:\n%s", s)
		}
	}
	if strings.Count(s, "for: 10m") != 1 {
		t.Fatalf("expected one for: 10m:\n%s", s)
	}
}

func TestMultilineExprInsertsAfterFullValue(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"literal", `groups:
  - name: g
    rules:
      - alert: Multi
        expr: |
          sum(rate(x[5m]))
            > 0.8
        labels:
          severity: warning
`},
		{"folded", `groups:
  - name: g
    rules:
      - alert: Multi
        expr: >
          sum(rate(x[5m]))
          > 0.8
        labels:
          severity: warning
`},
		{"quoted", `groups:
  - name: g
    rules:
      - alert: Multi
        expr: "sum(rate(x[5m]))
          > 0.8"
        labels:
          severity: warning
`},
		{"plain", `groups:
  - name: g
    rules:
      - alert: Multi
        expr: sum(rate(x[5m]))
          > 0.8
        labels:
          severity: warning
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			updated, err := applyInPlace([]byte(tc.raw), "Multi", "", 10*time.Minute, 0)
			if err != nil {
				t.Fatal(err)
			}
			s := string(updated)
			if strings.Contains(s, "expr: |\n        for:") || strings.Contains(s, "expr: >\n        for:") {
				t.Fatalf("for inserted inside expr block:\n%s", s)
			}
			if !strings.Contains(s, "for: 10m") {
				t.Fatalf("missing for:\n%s", s)
			}
			if err := verifyPatch([]byte(tc.raw), updated, "Multi", Options{}, 10*time.Minute, 0); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPatchPreservesCRLF(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.yml")
	raw := "groups:\r\n  - name: g\r\n    rules:\r\n      - alert: CRLFAlert\r\n        expr: up == 0\r\n        labels:\r\n          severity: warning\r\n"
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := SuggestForFile(path, "CRLFAlert", 5*time.Minute, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Unified, "\r\n") {
		t.Fatalf("expected CRLF patch:\n%q", res.Unified)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	run("git", "init")
	run("git", "config", "core.autocrlf", "false")
	run("git", "add", "rules.yml")
	run("git", "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-m", "init")
	diffPath := filepath.Join(dir, "p.diff")
	if err := os.WriteFile(diffPath, []byte(res.Unified), 0o644); err != nil {
		t.Fatal(err)
	}
	run("git", "apply", "p.diff")
	patched, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patched), "\r\n") {
		t.Fatal("CRLF not preserved")
	}
	if !strings.Contains(string(patched), "for: 5m") {
		t.Fatalf("%s", patched)
	}
}

func TestFlowStyleAlert(t *testing.T) {
	raw := "groups:\n- name: g\n  rules:\n  - {alert: FlowAlert, expr: up==0}\n"
	updated, err := applyInPlace([]byte(raw), "FlowAlert", "", 5*time.Minute, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updated), "for:") {
		t.Fatalf("%s", updated)
	}
	if err := validateYAML(updated); err != nil {
		t.Fatal(err)
	}
}

func TestDuplicateAlertNameDisambiguateByExpr(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.yml")
	raw := `groups:
  - name: kubernetes.certificates
    rules:
      - alert: KubeClientCertificateExpiration
        expr: apiserver_client_certificate_expiration_seconds_count{job="apiserver"} > 0 and histogram_quantile(0.01, sum by (job, le) (rate(apiserver_client_certificate_expiration_seconds_bucket{job="apiserver"}[5m]))) < 604800
        for: 5m
        labels:
          severity: warning
      - alert: KubeClientCertificateExpiration
        expr: apiserver_client_certificate_expiration_seconds_count{job="apiserver"} > 0 and histogram_quantile(0.01, sum by (job, le) (rate(apiserver_client_certificate_expiration_seconds_bucket{job="apiserver"}[5m]))) < 86400
        labels:
          severity: critical
`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	expr := `apiserver_client_certificate_expiration_seconds_count{job="apiserver"} > 0 and histogram_quantile(0.01, sum by (job, le) (rate(apiserver_client_certificate_expiration_seconds_bucket{job="apiserver"}[5m]))) < 86400`
	res, err := SuggestForFileOpts(path, "KubeClientCertificateExpiration", 15*time.Minute, 0, Options{
		Group:  "kubernetes.certificates",
		Expr:   expr,
		Labels: map[string]string{"severity": "critical"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Unified, "+        for: 15m") {
		t.Fatalf("expected for on critical rule:\n%s", res.Unified)
	}
	if strings.Count(res.Unified, "for: 15m") != 1 {
		t.Fatalf("must patch only one rule:\n%s", res.Unified)
	}
	// Sibling warning rule keeps for: 5m
	if strings.Contains(res.Unified, "-        for: 5m") {
		t.Fatalf("must not modify sibling warning rule:\n%s", res.Unified)
	}

	_, err = SuggestForFileOpts(path, "KubeClientCertificateExpiration", 15*time.Minute, 0, Options{Group: "wrong.group"})
	if err == nil || !strings.Contains(err.Error(), "group") {
		t.Fatalf("expected clear group mismatch error, got %v", err)
	}
}
