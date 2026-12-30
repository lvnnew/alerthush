# HTML report

```bash
alerthush report --snapshot examples/demo.json -o report.html
```

Self-contained single file: Overview, Findings (filterable), Alerts table with sparklines + hour-of-day heatmap, per-alert detail, light/dark theme toggle. Open with a hash: `report.html#findings` or `report.html#alert/AcmeAPIHighLatency`.

Stdout when `-o` is set: one success line with path and size. Never writes to the Prometheus server.
