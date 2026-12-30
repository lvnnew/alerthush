package snapshot

import (
	"strings"
	"testing"
	"time"
)

func TestStepCoarserWarning(t *testing.T) {
	msg := StepCoarserWarning(true, 5*time.Minute, 30*time.Second)
	if msg == "" || !strings.Contains(msg, "--step") || !strings.Contains(msg, "5m") {
		t.Fatalf("expected explicit user --step warning, got %q", msg)
	}
	if StepCoarserWarning(false, 5*time.Minute, 30*time.Second) != "" {
		t.Fatal("adaptive step should not use the user-supplied warning")
	}
	if StepCoarserWarning(true, 15*time.Second, 30*time.Second) != "" {
		t.Fatal("finer step should not warn")
	}
}
