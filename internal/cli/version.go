package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lvnnew/alerthush/internal/version"
)

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "version",
		Short:   "Print version, commit, and build date",
		Example: `  alerthush version`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _ = fmt.Fprintf(os.Stdout, "alerthush %s\ncommit=%s date=%s\n", version.Version, version.Commit, version.Date)
			return nil
		},
	}
}
