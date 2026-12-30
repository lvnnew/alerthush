# End-to-end tests

Spins up a real Prometheus binary (downloaded on demand), loads `rules.yml`, and runs `alerthush` scan + analysis against it.

```bash
go test -tags e2e -count=1 ./test/e2e/ -timeout 5m
```

Optional: `PROMETHEUS_BINARY=/path/to/prometheus` skips the download.
