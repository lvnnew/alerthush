package snapshot

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/lvnnew/alerthush/internal/prom"
)

const SchemaVersion = 1

// Snapshot is a portable JSON capture of Prometheus alert history + rules.
type Snapshot struct {
	SchemaVersion int       `json:"schema_version"`
	ToolVersion   string    `json:"tool_version"`
	CreatedAt     time.Time `json:"created_at"`

	Source SourceMeta `json:"source"`
	Window WindowMeta `json:"window"`

	Rules    []prom.RuleGroup `json:"rules"`
	Series   []prom.Series    `json:"series"` // ALERTS samples (firing + pending)
	Missing  []string         `json:"missing_metrics,omitempty"`
	Notes    []string         `json:"notes,omitempty"`
	Warnings []string         `json:"warnings,omitempty"`
}

// SourceMeta describes the Prometheus endpoint.
type SourceMeta struct {
	URL       string            `json:"url"`
	BuildInfo map[string]string `json:"build_info,omitempty"`
	Flags     map[string]string `json:"flags,omitempty"`
}

// WindowMeta describes the requested vs available history.
type WindowMeta struct {
	Requested time.Duration `json:"requested_ns"`
	Start     time.Time     `json:"start"`
	End       time.Time     `json:"end"`
	Step      time.Duration `json:"step_ns"`
	// AvailableStart is the earliest ALERTS sample actually observed.
	AvailableStart time.Time `json:"available_start,omitempty"`
	// HistoryShort is true when available history is shorter than requested window.
	HistoryShort bool   `json:"history_short"`
	HistoryNote  string `json:"history_note,omitempty"`
}

// MarshalJSON customizes duration fields as strings for readability while keeping ns.
type windowWire struct {
	Requested      string    `json:"requested"`
	RequestedNS    int64     `json:"requested_ns"`
	Start          time.Time `json:"start"`
	End            time.Time `json:"end"`
	Step           string    `json:"step"`
	StepNS         int64     `json:"step_ns"`
	AvailableStart time.Time `json:"available_start,omitempty"`
	HistoryShort   bool      `json:"history_short"`
	HistoryNote    string    `json:"history_note,omitempty"`
}

// Save writes the snapshot as indented JSON.
func (s *Snapshot) Save(path string) error {
	raw, err := s.Marshal()
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// Marshal encodes the snapshot.
func (s *Snapshot) Marshal() ([]byte, error) {
	type alias Snapshot
	wire := struct {
		*alias
		Window windowWire `json:"window"`
	}{
		alias: (*alias)(s),
		Window: windowWire{
			Requested:      s.Window.Requested.String(),
			RequestedNS:    int64(s.Window.Requested),
			Start:          s.Window.Start,
			End:            s.Window.End,
			Step:           s.Window.Step.String(),
			StepNS:         int64(s.Window.Step),
			AvailableStart: s.Window.AvailableStart,
			HistoryShort:   s.Window.HistoryShort,
			HistoryNote:    s.Window.HistoryNote,
		},
	}
	return json.MarshalIndent(wire, "", "  ")
}

// Load reads a snapshot from disk.
func Load(path string) (*Snapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

// Parse decodes a snapshot from JSON bytes.
func Parse(raw []byte) (*Snapshot, error) {
	var wire struct {
		SchemaVersion int              `json:"schema_version"`
		ToolVersion   string           `json:"tool_version"`
		CreatedAt     time.Time        `json:"created_at"`
		Source        SourceMeta       `json:"source"`
		Window        windowWire       `json:"window"`
		Rules         []prom.RuleGroup `json:"rules"`
		Series        []prom.Series    `json:"series"`
		Missing       []string         `json:"missing_metrics"`
		Notes         []string         `json:"notes"`
		Warnings      []string         `json:"warnings"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("parse snapshot: %w", err)
	}
	s := &Snapshot{
		SchemaVersion: wire.SchemaVersion,
		ToolVersion:   wire.ToolVersion,
		CreatedAt:     wire.CreatedAt,
		Source:        wire.Source,
		Rules:         wire.Rules,
		Series:        wire.Series,
		Missing:       wire.Missing,
		Notes:         wire.Notes,
		Warnings:      wire.Warnings,
	}
	s.Window = WindowMeta{
		Start:          wire.Window.Start,
		End:            wire.Window.End,
		AvailableStart: wire.Window.AvailableStart,
		HistoryShort:   wire.Window.HistoryShort,
		HistoryNote:    wire.Window.HistoryNote,
	}
	if wire.Window.RequestedNS != 0 {
		s.Window.Requested = time.Duration(wire.Window.RequestedNS)
	} else if wire.Window.Requested != "" {
		d, err := time.ParseDuration(wire.Window.Requested)
		if err != nil {
			return nil, fmt.Errorf("window.requested: %w", err)
		}
		s.Window.Requested = d
	}
	if wire.Window.StepNS != 0 {
		s.Window.Step = time.Duration(wire.Window.StepNS)
	} else if wire.Window.Step != "" {
		d, err := time.ParseDuration(wire.Window.Step)
		if err != nil {
			return nil, fmt.Errorf("window.step: %w", err)
		}
		s.Window.Step = d
	}
	return s, nil
}
