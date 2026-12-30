package prom

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"strings"
)

// AuthConfig holds Prometheus HTTP auth settings from env / flags.
type AuthConfig struct {
	BearerToken     string
	BearerTokenFile string
	BasicUser       string
	BasicPassword   string
	Headers         []string // "Key: Value"
	CAFile          string
	CertFile        string
	KeyFile         string
	InsecureSkipTLS bool
	ServerName      string
}

// FromEnv loads auth from ALERTHUSH_* / PROMETHEUS_* environment variables.
func FromEnv() AuthConfig {
	return AuthConfig{
		BearerToken:     firstEnv("ALERTHUSH_BEARER_TOKEN", "PROMETHEUS_BEARER_TOKEN"),
		BearerTokenFile: firstEnv("ALERTHUSH_BEARER_TOKEN_FILE", "PROMETHEUS_BEARER_TOKEN_FILE"),
		BasicUser:       firstEnv("ALERTHUSH_BASIC_USER", "PROMETHEUS_BASIC_USER"),
		BasicPassword:   firstEnv("ALERTHUSH_BASIC_PASSWORD", "PROMETHEUS_BASIC_PASSWORD"),
		Headers:         splitHeaders(firstEnv("ALERTHUSH_HEADERS", "PROMETHEUS_HEADERS")),
		CAFile:          firstEnv("ALERTHUSH_CA_FILE", "PROMETHEUS_CA_FILE"),
		CertFile:        firstEnv("ALERTHUSH_CERT_FILE", "PROMETHEUS_CERT_FILE"),
		KeyFile:         firstEnv("ALERTHUSH_KEY_FILE", "PROMETHEUS_KEY_FILE"),
		InsecureSkipTLS: envTruthy(firstEnv("ALERTHUSH_INSECURE_SKIP_VERIFY", "PROMETHEUS_INSECURE_SKIP_VERIFY")),
		ServerName:      firstEnv("ALERTHUSH_TLS_SERVER_NAME", "PROMETHEUS_TLS_SERVER_NAME"),
	}
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func envTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func splitHeaders(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ";")
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (a AuthConfig) roundTripper(base http.RoundTripper) (http.RoundTripper, error) {
	if base == nil {
		base = http.DefaultTransport
	}
	tlsCfg, err := a.tlsConfig()
	if err != nil {
		return nil, err
	}
	if t, ok := base.(*http.Transport); ok {
		clone := t.Clone()
		if tlsCfg != nil {
			clone.TLSClientConfig = tlsCfg
		}
		base = clone
	} else if tlsCfg != nil {
		base = &http.Transport{TLSClientConfig: tlsCfg}
	}
	token := a.BearerToken
	if token == "" && a.BearerTokenFile != "" {
		b, err := os.ReadFile(a.BearerTokenFile)
		if err != nil {
			return nil, fmt.Errorf("read bearer token file: %w", err)
		}
		token = strings.TrimSpace(string(b))
	}
	headers := map[string]string{}
	for _, h := range a.Headers {
		k, v, ok := strings.Cut(h, ":")
		if !ok {
			return nil, fmt.Errorf("invalid header %q (want Key: Value)", h)
		}
		headers[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return &authRoundTripper{
		base:    base,
		bearer:  token,
		basic:   basicAuth(a.BasicUser, a.BasicPassword),
		headers: headers,
	}, nil
}

func (a AuthConfig) tlsConfig() (*tls.Config, error) {
	need := a.CAFile != "" || a.CertFile != "" || a.KeyFile != "" || a.InsecureSkipTLS || a.ServerName != ""
	if !need {
		return nil, nil
	}
	cfg := &tls.Config{
		InsecureSkipVerify: a.InsecureSkipTLS, //nolint:gosec // intentional opt-in
		ServerName:         a.ServerName,
	}
	if a.CAFile != "" {
		pem, err := os.ReadFile(a.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read CA file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no certificates in CA file %s", a.CAFile)
		}
		cfg.RootCAs = pool
	}
	if a.CertFile != "" || a.KeyFile != "" {
		if a.CertFile == "" || a.KeyFile == "" {
			return nil, fmt.Errorf("both cert and key files are required for mTLS")
		}
		cert, err := tls.LoadX509KeyPair(a.CertFile, a.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("load client cert: %w", err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}

func basicAuth(user, pass string) string {
	if user == "" {
		return ""
	}
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
}

type authRoundTripper struct {
	base    http.RoundTripper
	bearer  string
	basic   string
	headers map[string]string
}

func (rt *authRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	if rt.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+rt.bearer)
	} else if rt.basic != "" {
		r.Header.Set("Authorization", "Basic "+rt.basic)
	}
	for k, v := range rt.headers {
		r.Header.Set(k, v)
	}
	return rt.base.RoundTrip(r)
}
