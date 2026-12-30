package prom

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client talks to a Prometheus-compatible HTTP API (read-only).
type Client struct {
	base   *url.URL
	http   *http.Client
	gentle time.Duration // pause between chunked range queries
}

// Options configures the client.
type Options struct {
	URL     string
	Auth    AuthConfig
	Timeout time.Duration
	Gentle  time.Duration // delay between range chunks (default 50ms)
}

// New builds a Client.
func New(opts Options) (*Client, error) {
	if opts.URL == "" {
		return nil, fmt.Errorf("prometheus URL is required")
	}
	u, _, err := ParseBaseURL(opts.URL)
	if err != nil {
		return nil, err
	}
	auth := opts.Auth
	// Lift URL userinfo into basic auth, then strip credentials from the base URL.
	if u.User != nil {
		if auth.BasicUser == "" {
			auth.BasicUser = u.User.Username()
			if p, ok := u.User.Password(); ok {
				auth.BasicPassword = p
			}
		}
		u.User = nil
	}
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = 60 * time.Second
	}
	rt, err := auth.roundTripper(http.DefaultTransport)
	if err != nil {
		return nil, err
	}
	gentle := opts.Gentle
	if gentle == 0 {
		gentle = 50 * time.Millisecond
	}
	return &Client{
		base:   u,
		http:   &http.Client{Timeout: timeout, Transport: rt},
		gentle: gentle,
	}, nil
}

// BaseURL returns the credential-free base URL.
func (c *Client) BaseURL() string {
	if c == nil || c.base == nil {
		return ""
	}
	return c.base.String()
}

// Sample is a single timestamped value.
type Sample struct {
	T time.Time
	V float64
}

// Series is a labeled time series.
type Series struct {
	Metric map[string]string `json:"metric"`
	Values []Sample          `json:"values"`
}

// InstantVector is an instant-query result series.
type InstantVector struct {
	Metric map[string]string
	T      time.Time
	V      float64
}

type apiResponse struct {
	Status    string          `json:"status"`
	Data      json.RawMessage `json:"data"`
	ErrorType string          `json:"errorType"`
	Error     string          `json:"error"`
	Warnings  []string        `json:"warnings"`
}

type queryData struct {
	ResultType string          `json:"resultType"`
	Result     json.RawMessage `json:"result"`
}

type matrixSeries struct {
	Metric map[string]string `json:"metric"`
	Values [][]any           `json:"values"`
}

type vectorSeries struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value"`
}

// QueryRange runs a PromQL range query, chunking to stay within server limits.
func (c *Client) QueryRange(ctx context.Context, query string, start, end time.Time, step time.Duration) ([]Series, []string, error) {
	if !end.After(start) {
		return nil, nil, fmt.Errorf("end must be after start")
	}
	if step <= 0 {
		step = time.Minute
	}
	// Chunk by ~6h of samples or 10k points, whichever is smaller window.
	maxPoints := 10000
	chunkDur := time.Duration(maxPoints) * step
	if chunkDur > 6*time.Hour {
		chunkDur = 6 * time.Hour
	}
	if chunkDur < step*10 {
		chunkDur = step * 10
	}

	merged := map[string]*Series{}
	var warnings []string
	for t0 := start; t0.Before(end); {
		t1 := t0.Add(chunkDur)
		if t1.After(end) {
			t1 = end
		}
		part, warn, err := c.queryRangeOnce(ctx, query, t0, t1, step)
		if err != nil {
			return nil, warnings, err
		}
		warnings = append(warnings, warn...)
		for i := range part {
			key := seriesKey(part[i].Metric)
			if existing, ok := merged[key]; ok {
				existing.Values = append(existing.Values, part[i].Values...)
			} else {
				cp := part[i]
				merged[key] = &cp
			}
		}
		t0 = t1
		if t0.Before(end) && c.gentle > 0 {
			select {
			case <-ctx.Done():
				return nil, warnings, ctx.Err()
			case <-time.After(c.gentle):
			}
		}
	}
	out := make([]Series, 0, len(merged))
	for _, s := range merged {
		out = append(out, *s)
	}
	return out, warnings, nil
}

func (c *Client) queryRangeOnce(ctx context.Context, query string, start, end time.Time, step time.Duration) ([]Series, []string, error) {
	q := url.Values{}
	q.Set("query", query)
	q.Set("start", formatTS(start))
	q.Set("end", formatTS(end))
	q.Set("step", strconv.FormatFloat(step.Seconds(), 'f', -1, 64))
	body, warn, err := c.get(ctx, "/api/v1/query_range", q)
	if err != nil {
		return nil, warn, err
	}
	var qd queryData
	if err := json.Unmarshal(body, &qd); err != nil {
		return nil, warn, fmt.Errorf("decode query_range: %w", err)
	}
	var raw []matrixSeries
	if err := json.Unmarshal(qd.Result, &raw); err != nil {
		return nil, warn, fmt.Errorf("decode matrix: %w", err)
	}
	out := make([]Series, 0, len(raw))
	for _, r := range raw {
		s := Series{Metric: r.Metric}
		for _, pair := range r.Values {
			ts, val, err := parseSample(pair)
			if err != nil {
				continue
			}
			s.Values = append(s.Values, Sample{T: ts, V: val})
		}
		out = append(out, s)
	}
	return out, warn, nil
}

// QueryInstant runs an instant PromQL query.
func (c *Client) QueryInstant(ctx context.Context, query string, ts time.Time) ([]InstantVector, []string, error) {
	q := url.Values{}
	q.Set("query", query)
	if !ts.IsZero() {
		q.Set("time", formatTS(ts))
	}
	body, warn, err := c.get(ctx, "/api/v1/query", q)
	if err != nil {
		return nil, warn, err
	}
	var qd queryData
	if err := json.Unmarshal(body, &qd); err != nil {
		return nil, warn, fmt.Errorf("decode query: %w", err)
	}
	var raw []vectorSeries
	if err := json.Unmarshal(qd.Result, &raw); err != nil {
		return nil, warn, fmt.Errorf("decode vector: %w", err)
	}
	out := make([]InstantVector, 0, len(raw))
	for _, r := range raw {
		ts, val, err := parseSample(r.Value)
		if err != nil {
			continue
		}
		out = append(out, InstantVector{Metric: r.Metric, T: ts, V: val})
	}
	return out, warn, nil
}

// Metadata returns metric metadata entries for name (empty = all, may be truncated by server).
func (c *Client) Metadata(ctx context.Context, metric string) (map[string][]MetricMeta, []string, error) {
	q := url.Values{}
	if metric != "" {
		q.Set("metric", metric)
	}
	body, warn, err := c.get(ctx, "/api/v1/metadata", q)
	if err != nil {
		// Some compatible APIs omit metadata; treat as empty.
		if isNotFound(err) {
			return map[string][]MetricMeta{}, warn, nil
		}
		return nil, warn, err
	}
	var meta map[string][]MetricMeta
	if err := json.Unmarshal(body, &meta); err != nil {
		return nil, warn, fmt.Errorf("decode metadata: %w", err)
	}
	return meta, warn, nil
}

// MetricMeta is Prometheus metric metadata.
type MetricMeta struct {
	Type string `json:"type"`
	Help string `json:"help"`
	Unit string `json:"unit"`
}

// SeriesNames checks whether a metric name has any series (via series API or instant query).
func (c *Client) HasSeries(ctx context.Context, metric string) (bool, error) {
	q := url.Values{}
	q.Set("match[]", metric)
	q.Set("start", formatTS(time.Now().Add(-5*time.Minute)))
	q.Set("end", formatTS(time.Now()))
	reqURL := c.base.JoinPath("/api/v1/series")
	reqURL.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL.String(), nil)
	if err != nil {
		return false, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return false, err
	}
	if resp.StatusCode == http.StatusNotFound {
		// Fall back to instant count query.
		vecs, _, err := c.QueryInstant(ctx, fmt.Sprintf("count(%s)", metric), time.Time{})
		if err != nil {
			return false, nil // unknown — don't fail scan
		}
		return len(vecs) > 0, nil
	}
	var ar apiResponse
	if err := json.Unmarshal(raw, &ar); err != nil {
		return false, err
	}
	if ar.Status != "success" {
		return false, nil
	}
	var series []map[string]string
	if err := json.Unmarshal(ar.Data, &series); err != nil {
		return false, nil
	}
	return len(series) > 0, nil
}

// BuildInfo fetches Prometheus build info if available.
func (c *Client) BuildInfo(ctx context.Context) (map[string]string, error) {
	body, _, err := c.get(ctx, "/api/v1/status/buildinfo", nil)
	if err != nil {
		return nil, err
	}
	var info map[string]string
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, err
	}
	return info, nil
}

// Flags fetches runtime flags (used to detect retention hints).
func (c *Client) Flags(ctx context.Context) (map[string]string, error) {
	body, _, err := c.get(ctx, "/api/v1/status/flags", nil)
	if err != nil {
		return nil, err
	}
	var flags map[string]string
	if err := json.Unmarshal(body, &flags); err != nil {
		return nil, err
	}
	return flags, nil
}

// EarliestSample probes how far back ALERTS data goes (binary-ish search via range).
func (c *Client) EarliestALERTS(ctx context.Context, lookback time.Duration) (time.Time, error) {
	end := time.Now()
	start := end.Add(-lookback)
	// Query with coarse step; take min timestamp across series.
	series, _, err := c.QueryRange(ctx, "ALERTS", start, end, lookback/100)
	if err != nil {
		return time.Time{}, err
	}
	var earliest time.Time
	for _, s := range series {
		for _, v := range s.Values {
			if earliest.IsZero() || v.T.Before(earliest) {
				earliest = v.T
			}
		}
	}
	return earliest, nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values) (json.RawMessage, []string, error) {
	u := c.base.JoinPath(strings.TrimPrefix(path, "/"))
	if q != nil {
		u.RawQuery = q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil, &HTTPError{Status: resp.StatusCode, Body: string(raw)}
	}
	if resp.StatusCode >= 300 {
		return nil, nil, &HTTPError{Status: resp.StatusCode, Body: string(raw)}
	}
	var ar apiResponse
	if err := json.Unmarshal(raw, &ar); err != nil {
		return nil, nil, fmt.Errorf("decode API response: %w", err)
	}
	if ar.Status != "success" {
		msg := ar.Error
		if msg == "" {
			msg = string(raw)
		}
		return nil, ar.Warnings, fmt.Errorf("prometheus API error (%s): %s", ar.ErrorType, msg)
	}
	return ar.Data, ar.Warnings, nil
}

// HTTPError is a non-2xx API response.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.Status, truncate(e.Body, 200))
}

func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	if he, ok := err.(*HTTPError); ok {
		return he.Status == http.StatusNotFound
	}
	return false
}

func formatTS(t time.Time) string {
	return strconv.FormatFloat(float64(t.UnixNano())/1e9, 'f', 3, 64)
}

func parseSample(pair []any) (time.Time, float64, error) {
	if len(pair) < 2 {
		return time.Time{}, 0, fmt.Errorf("short sample")
	}
	var ts float64
	switch v := pair[0].(type) {
	case float64:
		ts = v
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return time.Time{}, 0, err
		}
		ts = f
	case string:
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return time.Time{}, 0, err
		}
		ts = f
	default:
		return time.Time{}, 0, fmt.Errorf("bad timestamp type %T", pair[0])
	}
	var val float64
	switch v := pair[1].(type) {
	case string:
		if strings.EqualFold(v, "NaN") || strings.EqualFold(v, "+Inf") || strings.EqualFold(v, "-Inf") {
			return time.Time{}, 0, fmt.Errorf("non-finite sample")
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return time.Time{}, 0, err
		}
		val = f
	case float64:
		val = v
	default:
		return time.Time{}, 0, fmt.Errorf("bad value type %T", pair[1])
	}
	if math.IsNaN(val) || math.IsInf(val, 0) {
		// Stale markers / NaNs end an alert episode; skip the point.
		return time.Time{}, 0, fmt.Errorf("non-finite sample")
	}
	sec := int64(ts)
	nsec := int64((ts - float64(sec)) * 1e9)
	return time.Unix(sec, nsec).UTC(), val, nil
}

func seriesKey(m map[string]string) string {
	if len(m) == 0 {
		return "{}"
	}
	parts := make([]string, 0, len(m))
	for k, v := range m {
		parts = append(parts, k+"="+v)
	}
	// unstable map order is fine for merge within one process as long as consistent per call —
	// sort for stability.
	for i := 0; i < len(parts); i++ {
		for j := i + 1; j < len(parts); j++ {
			if parts[j] < parts[i] {
				parts[i], parts[j] = parts[j], parts[i]
			}
		}
	}
	return strings.Join(parts, ",")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// SuggestStep picks a sampling step for a window.
// evalInterval, when >0, caps the step so flaps shorter than evaluation are visible.
// Step is never larger than 1m when an evaluation interval is known, and is aligned
// to a fixed boundary-friendly duration.
func SuggestStep(window, evalInterval time.Duration) time.Duration {
	var step time.Duration
	switch {
	case window <= 6*time.Hour:
		step = 15 * time.Second
	case window <= 48*time.Hour:
		step = 30 * time.Second
	case window <= 14*24*time.Hour:
		step = time.Minute
	case window <= 30*24*time.Hour:
		step = time.Minute
	default:
		step = time.Minute
	}
	if evalInterval > 0 {
		if evalInterval < step {
			step = evalInterval
		}
		// Never sample coarser than 1m when we know eval interval.
		if step > time.Minute {
			step = time.Minute
		}
		// Prefer not going finer than eval (wastes queries); allow equal.
		if step < evalInterval && evalInterval <= time.Minute {
			step = evalInterval
		}
	}
	return alignStep(step)
}

func alignStep(step time.Duration) time.Duration {
	candidates := []time.Duration{
		15 * time.Second,
		30 * time.Second,
		time.Minute,
		2 * time.Minute,
		5 * time.Minute,
	}
	for _, c := range candidates {
		if step <= c {
			return c
		}
	}
	return time.Minute
}

// AlignTime floors t to a step boundary (UTC unix).
func AlignTime(t time.Time, step time.Duration) time.Time {
	if step <= 0 {
		return t.UTC()
	}
	sec := t.UTC().Unix()
	s := int64(step / time.Second)
	if s <= 0 {
		return t.UTC()
	}
	return time.Unix(sec-sec%s, 0).UTC()
}

// MinEvalInterval returns the smallest rule-group interval (seconds → duration).
func MinEvalInterval(groups []RuleGroup) time.Duration {
	var min time.Duration
	for _, g := range groups {
		if g.Interval <= 0 {
			continue
		}
		d := time.Duration(g.Interval * float64(time.Second))
		if min == 0 || d < min {
			min = d
		}
	}
	return min
}
