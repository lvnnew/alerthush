package prom

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// SeriesCache caches HasSeries results for one scan.
type SeriesCache struct {
	mu    sync.Mutex
	cache map[string]bool
}

func NewSeriesCache() *SeriesCache {
	return &SeriesCache{cache: map[string]bool{}}
}

// HasSeriesCached checks cache then probes.
func (c *Client) HasSeriesCached(ctx context.Context, cache *SeriesCache, metric string) (bool, error) {
	if cache != nil {
		cache.mu.Lock()
		if v, ok := cache.cache[metric]; ok {
			cache.mu.Unlock()
			return v, nil
		}
		cache.mu.Unlock()
	}
	ok, err := c.HasSeries(ctx, metric)
	if err != nil {
		return false, err
	}
	if cache != nil {
		cache.mu.Lock()
		cache.cache[metric] = ok
		cache.mu.Unlock()
	}
	return ok, nil
}

// HasSeriesBatch probes many metrics via /api/v1/series with match[] batches.
// Missing metrics are those not present in any returned series __name__.
func (c *Client) HasSeriesBatch(ctx context.Context, metrics []string, batchSize int) (map[string]bool, error) {
	out := make(map[string]bool, len(metrics))
	if batchSize <= 0 {
		batchSize = 40
	}
	for i := 0; i < len(metrics); i += batchSize {
		end := i + batchSize
		if end > len(metrics) {
			end = len(metrics)
		}
		batch := metrics[i:end]
		present, err := c.seriesMatch(ctx, batch)
		if err != nil {
			// Fall back to per-metric.
			for _, m := range batch {
				ok, e := c.HasSeries(ctx, m)
				if e != nil {
					out[m] = true // fail open
					continue
				}
				out[m] = ok
			}
			continue
		}
		for _, m := range batch {
			out[m] = present[m]
		}
	}
	return out, nil
}

func (c *Client) seriesMatch(ctx context.Context, metrics []string) (map[string]bool, error) {
	q := url.Values{}
	for _, m := range metrics {
		q.Add("match[]", m)
	}
	q.Set("start", formatTS(time.Now().Add(-5*time.Minute)))
	q.Set("end", formatTS(time.Now()))
	reqURL := c.base.JoinPath("/api/v1/series")
	reqURL.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("series API: %s", truncate(string(raw), 200))
	}
	var ar apiResponse
	if err := json.Unmarshal(raw, &ar); err != nil {
		return nil, err
	}
	if ar.Status != "success" {
		return nil, fmt.Errorf("series API error: %s", ar.Error)
	}
	var series []map[string]string
	if err := json.Unmarshal(ar.Data, &series); err != nil {
		return nil, err
	}
	present := map[string]bool{}
	for _, s := range series {
		if n := s["__name__"]; n != "" {
			present[n] = true
		}
		// Also mark requested match names that appear as bare metric match.
		for _, m := range metrics {
			if s["__name__"] == m {
				present[m] = true
			}
		}
	}
	return present, nil
}
