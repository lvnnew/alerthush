package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lvnnew/alerthush/internal/version"
)

var (
	flagSnapshot string
	flagDemo     bool
	flagConfig   string
	flagFormat   string
	flagFailOn   string
	flagNoColor  bool
	flagWide     bool
	flagVerbose  bool
	flagURL      string
)

// Execute runs the alerthush CLI.
func Execute() error {
	return newRootCmd().Execute()
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "alerthush",
		Short: "Find noisy, flapping and dead Prometheus alerts from history",
		Long: `alerthush reads Prometheus ALERTS history and the rules API (read-only),
then points out flapping, always-on, noisy and broken alerts with evidence-backed fixes.

Examples:
  alerthush demo
  alerthush scan --url http://localhost:9090 --window 14d -o snap.json
  alerthush findings --snapshot snap.json
  alerthush report --snapshot snap.json -o report.html`,
		Version:       version.String(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.PersistentFlags().StringVarP(&flagSnapshot, "snapshot", "s", "", "path to scan snapshot JSON (env: ALERTHUSH_SNAPSHOT)")
	root.PersistentFlags().BoolVar(&flagDemo, "demo", false, "use the in-process demo snapshot (no temp file)")
	root.PersistentFlags().StringVarP(&flagConfig, "config", "c", "", "analysis config YAML")
	root.PersistentFlags().StringVar(&flagFormat, "format", "auto", "output format: auto|compact|table|json|csv|markdown")
	root.PersistentFlags().StringVar(&flagFailOn, "fail-on", "", "exit 2 if any finding ≥ severity (critical|high|medium|low|info)")
	root.PersistentFlags().BoolVar(&flagNoColor, "no-color", false, "disable ANSI colors (also honors NO_COLOR)")
	root.PersistentFlags().BoolVar(&flagWide, "wide", false, "do not truncate columns")
	root.PersistentFlags().BoolVarP(&flagVerbose, "verbose", "v", false, "verbose logging")
	root.PersistentFlags().StringVar(&flagURL, "url", "", "Prometheus base URL for live commands (env: ALERTHUSH_URL)")

	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if err := validateEnumFlags(); err != nil {
			return err
		}
		return nil
	}

	root.AddCommand(
		newScanCmd(),
		newTopCmd(),
		newFindingsCmd(),
		newExplainCmd(),
		newReportCmd(),
		newDemoCmd(),
		newVersionCmd(),
	)
	root.InitDefaultCompletionCmd()
	return root
}

// ExitCodeError requests a specific process exit code.
type ExitCodeError struct {
	Code int
	Msg  string
}

func (e *ExitCodeError) Error() string { return e.Msg }

// ExitWithError prints err and exits.
func ExitWithError(err error) {
	if err == nil {
		return
	}
	var ec *ExitCodeError
	if errors.As(err, &ec) {
		_, _ = fmt.Fprintln(os.Stderr, ec.Msg)
		os.Exit(ec.Code)
	}
	_, _ = fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
