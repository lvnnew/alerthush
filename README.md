# alerthush

Find noisy, flapping, always-on and dead Prometheus alerts from history — then get concrete, evidence-backed fixes. Point it at Prometheus; no extra storage.

**Site:** [lvnnew.github.io/alerthush](https://lvnnew.github.io/alerthush/)

[![CI](https://img.shields.io/github/actions/workflow/status/lvnnew/alerthush/ci.yml?branch=main)](https://github.com/lvnnew/alerthush/actions)
[![Release](https://img.shields.io/github/v/release/lvnnew/alerthush)](https://github.com/lvnnew/alerthush/releases)
[![Site](https://img.shields.io/badge/site-lvnnew.github.io-f59e0b)](https://lvnnew.github.io/alerthush/)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go)](https://go.dev/)
[![Go Report Card](https://goreportcard.com/badge/github.com/lvnnew/alerthush)](https://goreportcard.com/report/github.com/lvnnew/alerthush)

![Demo](assets/demo.gif)

## Install

```bash
# Binary (Linux amd64)
curl -sL "https://github.com/lvnnew/alerthush/releases/download/v0.1.0/alerthush_0.1.0_linux_amd64.tar.gz" | tar xz
./alerthush version

# Or latest published release
VERSION=$(curl -sL -o /dev/null -w '%{url_effective}' https://github.com/lvnnew/alerthush/releases/latest | sed 's#.*/v##')
curl -sL "https://github.com/lvnnew/alerthush/releases/download/v${VERSION}/alerthush_${VERSION}_linux_amd64.tar.gz" | tar xz

# Docker
docker run --rm ghcr.io/lvnnew/alerthush:0.1.0 demo
docker run --rm ghcr.io/lvnnew/alerthush:latest version

# Go
go install github.com/lvnnew/alerthush/cmd/alerthush@v0.1.0
```

## Quickstart

```bash
alerthush demo
alerthush scan --url http://localhost:9090 --window 14d -o snap.json
# VictoriaMetrics: metrics from VM, rules from vmalert
alerthush scan --url http://vm:8428 --rules-url http://vmalert:8880 --window 7d -o snap.json
alerthush findings --snapshot snap.json --fail-on high
alerthush report --snapshot snap.json -o report.html
```

## Commands

| Command | Description |
|---------|-------------|
| `scan` | Read-only collect of `ALERTS` history + rules API → JSON snapshot |
| `top` | Noisiest alerts by firing episode count (with sparklines) |
| `findings` | Hygiene findings with evidence and suggested fixes |
| `explain <alert>` | Deep-dive one alert; optional `--patch` for a local rules diff |
| `report` | Terminal summary; `-o` / `--html` writes a self-contained dashboard |
| `demo` | Showcase against the embedded invented dataset |
| `version` | Print version, commit, and build date |

Persistent flags: `--snapshot/-s`, `--config/-c`, `--url`, `--format auto\|compact\|table\|json\|csv\|markdown`, `--fail-on`, `--wide`, `--no-color` / `NO_COLOR`, `--verbose/-v`.

## Docs

- [Site](https://lvnnew.github.io/alerthush/) · [Authentication](docs/auth.md) · [Configuration](docs/configuration.md) · [CI gating](docs/ci-gating.md)
- [Findings reference](docs/findings.md) · [HTML report](docs/report.md) · [Roadmap](docs/roadmap.md) · [FAQ](docs/faq.md)
- [Changelog](CHANGELOG.md)

## License

Apache-2.0. **Not affiliated with the Prometheus authors, the CNCF, Grafana Labs, VictoriaMetrics, or any Prometheus-compatible vendor.**
