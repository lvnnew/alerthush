package prom

import (
	"context"
	"encoding/json"
	"fmt"
)

// RuleGroup is a Prometheus rule group from /api/v1/rules.
type RuleGroup struct {
	Name     string  `json:"name"`
	File     string  `json:"file"`
	Interval float64 `json:"interval"`
	Rules    []Rule  `json:"rules"`
}

// Rule is an alerting or recording rule.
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
}

type rulesData struct {
	Groups []RuleGroup `json:"groups"`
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
	return rd.Groups, warn, nil
}

// AlertingRules flattens alerting rules with group context.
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
