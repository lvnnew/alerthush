# Authentication

`alerthush scan` is **read-only**. Credentials come from the environment (never flags that would land in shell history by accident).

## Bearer token

```bash
export ALERTHUSH_BEARER_TOKEN=eyJ…
# or
export ALERTHUSH_BEARER_TOKEN_FILE=/run/secrets/prom-token
alerthush scan --url https://prometheus.example -o snap.json
```

`PROMETHEUS_BEARER_TOKEN` / `PROMETHEUS_BEARER_TOKEN_FILE` are also accepted.

## Basic auth

```bash
export ALERTHUSH_BASIC_USER=reader
export ALERTHUSH_BASIC_PASSWORD=secret
alerthush scan --url https://prometheus.example -o snap.json
```

## Custom headers

Semicolon-separated `Key: Value` pairs:

```bash
export ALERTHUSH_HEADERS='X-Scope-OrgID: acme; X-Request-Id: hush-1'
alerthush scan --url https://mimir.example/prometheus -o snap.json
```

## TLS

```bash
export ALERTHUSH_CA_FILE=/etc/ssl/certs/corp-ca.pem
export ALERTHUSH_CERT_FILE=/etc/certs/client.crt   # mTLS
export ALERTHUSH_KEY_FILE=/etc/certs/client.key
# optional:
export ALERTHUSH_TLS_SERVER_NAME=prometheus.example
export ALERTHUSH_INSECURE_SKIP_VERIFY=true          # last resort
```

## Compatible APIs

Works with Prometheus and Prometheus-compatible HTTP APIs (VictoriaMetrics, Mimir, Thanos Query) when they expose `/api/v1/query_range`, `/api/v1/rules`, and ideally `/api/v1/series`. Missing optional endpoints (metadata) are skipped.
