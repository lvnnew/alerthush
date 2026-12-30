# HTML report

```bash
alerthush demo   # writes a temp demo snapshot, then:
alerthush report --snapshot /tmp/alerthush-demo.json -o report.html
```

Self-contained single file: Overview (episode timeline, recommendations + estimated noise reduction), Findings (filterable), Alerts table with sparklines + hour-of-day heatmap, per-alert episode lane + detail, light/dark theme, approximation disclaimer in the footer. Open with a hash: `report.html#findings` or `report.html#alert/AcmeAPIHighLatency`.

Stdout when `-o` is set: one success line with path and size. Never writes to the Prometheus server.
