# CI gating

```bash
alerthush findings --snapshot snap.json --fail-on high
alerthush report --snapshot snap.json -o report.html --fail-on critical
```

Exit codes:

| Code | Meaning |
|------|---------|
| 0 | OK |
| 1 | Runtime / usage error |
| 2 | Findings at or above `--fail-on` |

Severity order: `critical > high > medium > low > info`.

### Live example

```bash
alerthush demo
alerthush findings -s /tmp/alerthush-demo.json --fail-on critical; echo exit=$?
```
