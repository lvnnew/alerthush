package report

import (
	_ "embed"
	"encoding/json"
	"html/template"
	"io"
	"strings"
)

//go:embed template.html
var htmlTemplate string

var reportTmpl = template.Must(template.New("report").Parse(htmlTemplate))

type htmlPage struct {
	Title   string
	Payload template.JS
}

// WriteHTML renders a self-contained HTML report.
func WriteHTML(w io.Writer, data Data) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	safe := strings.ReplaceAll(string(raw), "<", "\\u003c")
	return reportTmpl.Execute(w, htmlPage{Title: data.Title, Payload: template.JS(safe)})
}
