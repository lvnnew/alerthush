package prom

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// RuleGroup is a Prometheus / vmalert / Thanos rule group from /api/v1/rules.
type RuleGroup struct {
	Name     string  `json:"name"`
	File     string  `json:"file"`
	Interval float64 `json:"interval"` // seconds
	Rules    []Rule  `json:"rules"`

	IntervalSet bool `json:"-"`
}

// Rule is an alerting or recording rule.
//
// Duration / KeepFiring are always seconds. JSON accepts Prom/Thanos camelCase
// (keepFiringFor), vmalert snake_case (keep_firing_for), optional for alias,
// numeric seconds, or Go duration strings ("5m").
type Rule struct {
	Name        string            `json:"name"`
	Query       string            `json:"query"`
	Duration    float64           `json:"duration"` // `for` in seconds
	KeepFiring  float64           `json:"keepFiringFor"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	Health      string            `json:"health"`
	LastError   string            `json:"lastError"`
	Type        string            `json:"type"` // alerting | recording
	State       string            `json:"state"`

	DurationSet   bool `json:"-"`
	KeepFiringSet bool `json:"-"`
}

type rulesData struct {
	Groups []RuleGroup `json:"groups"`
}

// UnmarshalJSON accepts interval as seconds (number) or a duration string.
func (g *RuleGroup) UnmarshalJSON(data []byte) error {
	var wire struct {
		Name     string          `json:"name"`
		File     string          `json:"file"`
		Interval json.RawMessage `json:"interval"`
		Rules    []Rule          `json:"rules"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	g.Name = wire.Name
	g.File = wire.File
	g.Rules = wire.Rules
	if len(wire.Interval) > 0 && string(wire.Interval) != "null" {
		sec, err := parseSecondsJSON(wire.Interval)
		if err != nil {
			return fmt.Errorf("group %q interval: %w", g.Name, err)
		}
		g.Interval = sec
		g.IntervalSet = true
	}
	return nil
}

// UnmarshalJSON accepts Prom/Thanos/vmalert field name and value shapes.
func (r *Rule) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	if v, ok := raw["name"]; ok {
		if err := json.Unmarshal(v, &r.Name); err != nil {
			return fmt.Errorf("rule name: %w", err)
		}
	}
	if v, ok := raw["query"]; ok {
		if err := json.Unmarshal(v, &r.Query); err != nil {
			return fmt.Errorf("rule query: %w", err)
		}
	}
	if v, ok := raw["health"]; ok {
		_ = json.Unmarshal(v, &r.Health)
	}
	if v, ok := raw["lastError"]; ok {
		_ = json.Unmarshal(v, &r.LastError)
	}
	if v, ok := raw["type"]; ok {
		_ = json.Unmarshal(v, &r.Type)
	}
	if v, ok := raw["state"]; ok {
		_ = json.Unmarshal(v, &r.State)
	}

	if v, ok := firstRaw(raw, "duration", "for"); ok {
		sec, err := parseSecondsJSON(v)
		if err != nil {
			return fmt.Errorf("rule %q duration/for: %w", r.Name, err)
		}
		r.Duration = sec
		r.DurationSet = true
	}
	if v, ok := firstRaw(raw, "keepFiringFor", "keep_firing_for"); ok {
		sec, err := parseSecondsJSON(v)
		if err != nil {
			return fmt.Errorf("rule %q keep_firing_for: %w", r.Name, err)
		}
		r.KeepFiring = sec
		r.KeepFiringSet = true
	}

	if v, ok := raw["labels"]; ok && string(v) != "null" {
		labels, err := parseLabelMap(v)
		if err != nil {
			return fmt.Errorf("rule %q labels: %w", r.Name, err)
		}
		r.Labels = labels
	}
	if v, ok := raw["annotations"]; ok && string(v) != "null" {
		ann, err := parseLabelMap(v)
		if err != nil {
			return fmt.Errorf("rule %q annotations: %w", r.Name, err)
		}
		r.Annotations = ann
	}
	return nil
}

func firstRaw(raw map[string]json.RawMessage, keys ...string) (json.RawMessage, bool) {
	for _, k := range keys {
		if v, ok := raw[k]; ok && string(v) != "null" {
			return v, true
		}
	}
	return nil, false
}

// parseSecondsJSON accepts a JSON number (seconds) or a duration / numeric string.
func parseSecondsJSON(raw json.RawMessage) (float64, error) {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return 0, nil
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return 0, err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return 0, nil
		}
		if d, err := time.ParseDuration(s); err == nil {
			return d.Seconds(), nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, fmt.Errorf("not a duration or number %q", s)
		}
		return f, nil
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil {
		return 0, err
	}
	return f, nil
}

// parseLabelMap accepts {"k":"v"} or [{"name":"k","value":"v"}].
func parseLabelMap(raw json.RawMessage) (map[string]string, error) {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	switch raw[0] {
	case '{':
		var m map[string]string
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		return m, nil
	case '[':
		var arr []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil, err
		}
		m := make(map[string]string, len(arr))
		for _, e := range arr {
			if e.Name == "" {
				continue
			}
			m[e.Name] = e.Value
		}
		return m, nil
	default:
		return nil, fmt.Errorf("unexpected labels JSON %s", truncate(string(raw), 40))
	}
}

// Rules fetches /api/v1/rules.
func (c *Client) Rules(ctx context.Context) ([]RuleGroup, []string, error) {
	body, warn, err := c.get(ctx, "/api/v1/rules", nil)
	if err != nil {
		return nil, warn, err
	}
	var rd rulesData
	if err := json.Unmarshal(body, &rd); err != nil {
		return nil, warn, fmt.Errorf("decode rules: %w", err)
	}
	warn = append(warn, rulesParseWarnings(rd.Groups)...)
	return rd.Groups, warn, nil
}

func rulesParseWarnings(groups []RuleGroup) []string {
	var out []string
	for _, g := range groups {
		gname := g.Name
		if gname == "" {
			gname = g.File
		}
		if !g.IntervalSet {
			out = append(out, fmt.Sprintf(
				"rule group %q: interval field absent in /api/v1/rules; treating as 0", gname))
		}
		for _, r := range g.Rules {
			if r.Type == "recording" {
				continue
			}
			if r.Type == "" && r.Name == "" {
				continue
			}
			rname := r.Name
			if rname == "" {
				rname = "(unnamed)"
			}
			if !r.DurationSet {
				out = append(out, fmt.Sprintf(
					"alerting rule %q (group %q): duration/for absent in /api/v1/rules; treating as 0",
					rname, gname))
			}
			if !r.KeepFiringSet {
				out = append(out, fmt.Sprintf(
					"alerting rule %q (group %q): keep_firing_for/keepFiringFor absent in /api/v1/rules; treating as 0",
					rname, gname))
			}
		}
	}
	return out
}

// AlertingRule flattens alerting rules with group context.
type AlertingRule struct {
	Group    string
	File     string
	Interval float64
	Rule     Rule
}

// FlattenAlerting returns only alerting rules.
func FlattenAlerting(groups []RuleGroup) []AlertingRule {
	var out []AlertingRule
	for _, g := range groups {
		for _, r := range g.Rules {
			if r.Type != "" && r.Type != "alerting" {
				continue
			}
			// Older Prometheus may omit type; treat presence of duration/annotations as alerting.
			if r.Type == "" && r.Name == "" {
				continue
			}
			if r.Type == "recording" {
				continue
			}
			out = append(out, AlertingRule{
				Group:    g.Name,
				File:     g.File,
				Interval: g.Interval,
				Rule:     r,
			})
		}
	}
	return out
}
