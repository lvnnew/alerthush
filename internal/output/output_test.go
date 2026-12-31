package output

import (
	"strings"
	"testing"
)

func TestSparkline(t *testing.T) {
	s := Sparkline([]float64{0, 0.5, 1}, 3)
	if len([]rune(s)) != 3 {
		t.Fatalf("%q", s)
	}
	if !strings.Contains("▁▂▃▄▅▆▇█", string([]rune(s)[0])) {
		t.Fatalf("unexpected %q", s)
	}
}

func TestSparklineASCII(t *testing.T) {
	t.Setenv("ALERTHUSH_ASCII", "1")
	s := Sparkline([]float64{0, 0.5, 1}, 3)
	if len([]rune(s)) != 3 {
		t.Fatalf("%q", s)
	}
	if !strings.Contains(".:-=+*#%@", string([]rune(s)[0])) {
		t.Fatalf("unexpected %q", s)
	}
}

func TestTruncate(t *testing.T) {
	if Truncate("abcdef", 4) != "abc…" {
		t.Fatal(Truncate("abcdef", 4))
	}
}
