package snapshot

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	s := &Snapshot{
		SchemaVersion: SchemaVersion,
		ToolVersion:   "test",
		CreatedAt:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Source:        SourceMeta{URL: "http://localhost:9090"},
		Window: WindowMeta{
			Requested: 14 * 24 * time.Hour,
			Start:     time.Date(2025, 12, 18, 0, 0, 0, 0, time.UTC),
			End:       time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Step:      2 * time.Minute,
		},
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "snap.json")
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Window.Requested != s.Window.Requested {
		t.Fatalf("%v vs %v", got.Window.Requested, s.Window.Requested)
	}
	if got.Source.URL != s.Source.URL {
		t.Fatal(got.Source.URL)
	}
}

func TestLoadDemo(t *testing.T) {
	snap, err := LoadDemo()
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Rules) == 0 {
		t.Fatal("expected rules")
	}
	if len(snap.Series) == 0 {
		t.Fatal("expected series")
	}
}
