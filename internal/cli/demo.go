package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/lvnnew/alerthush/internal/snapshot"
)

func newDemoCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "demo",
		Short: "Run showcase commands against the embedded demo snapshot",
		Example: `  alerthush demo
  alerthush report --snapshot examples/demo.json -o report.html`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := resolveDemoSnapshot()
			if path == "" {
				return fmt.Errorf("demo snapshot not found")
			}
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			steps := []struct {
				name string
				args []string
			}{
				{"top", []string{"top", "--snapshot", path, "--limit", "8"}},
				{"findings", []string{"findings", "--snapshot", path}},
				{"explain", []string{"explain", "AcmeAPIHighLatency", "--snapshot", path}},
			}
			for _, s := range steps {
				_, _ = fmt.Fprintf(os.Stdout, "\n═══ demo: %s ═══\n", s.name)
				c := exec.Command(exe, s.args...)
				c.Stdout = os.Stdout
				c.Stderr = os.Stderr
				if err := c.Run(); err != nil {
					// Fall back to re-exec via os.Args[0] path if needed — still surface error.
					return fmt.Errorf("demo step %s: %w", s.name, err)
				}
			}
			_, _ = fmt.Fprintf(os.Stdout, "\nNext: alerthush report --snapshot %s -o report.html\n", path)
			return nil
		},
	}
	return cmd
}

func resolveDemoSnapshot() string {
	cwd, _ := os.Getwd()
	candidates := []string{
		"examples/demo.json",
		filepath.Join(cwd, "examples/demo.json"),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			abs, _ := filepath.Abs(p)
			return abs
		}
	}
	snap, err := snapshot.LoadDemo()
	if err != nil {
		return ""
	}
	tmp := filepath.Join(os.TempDir(), "alerthush-demo.json")
	if err := snap.Save(tmp); err != nil {
		return ""
	}
	return tmp
}
