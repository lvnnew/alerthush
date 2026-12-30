package prom

import (
	"net/url"
	"strings"
)

// RedactURL strips userinfo (credentials) from a URL string for logs and snapshots.
func RedactURL(raw string) string {
	if raw == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		// Best-effort strip of user:pass@ before host.
		if i := strings.Index(raw, "://"); i >= 0 {
			rest := raw[i+3:]
			if at := strings.Index(rest, "@"); at >= 0 {
				return raw[:i+3] + rest[at+1:]
			}
		}
		return raw
	}
	u.User = nil
	return u.String()
}

// ParseBaseURL parses and validates a Prometheus base URL, stripping credentials from the returned URL.
func ParseBaseURL(raw string) (*url.URL, string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", err
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, "", errInvalidURL(raw)
	}
	safe := *u
	safe.User = nil
	return u, safe.String(), nil
}

type invalidURLError string

func errInvalidURL(raw string) error {
	return invalidURLError(RedactURL(raw))
}

func (e invalidURLError) Error() string {
	return "invalid prometheus URL \"" + string(e) + "\" (need scheme and host)"
}
