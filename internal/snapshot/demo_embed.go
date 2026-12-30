package snapshot

import (
	_ "embed"
)

//go:embed embed/demo.json
var demoJSON []byte

// LoadDemo returns the embedded demo snapshot.
func LoadDemo() (*Snapshot, error) {
	return Parse(demoJSON)
}

// DemoPath is the checked-in examples path.
func DemoPath() string {
	return "examples/demo.json"
}
