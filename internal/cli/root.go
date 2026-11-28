// Package cli assembles the tasker command tree.
package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// version is the version tasker reports. It is a placeholder until releases
// stamp it at build time.
const version = "dev"

// colorMode is the value of the --color flag: auto, always or never.
var colorMode string

// Execute runs the tasker command tree and exits with a non-zero status on
// failure.
func Execute() {
	if err := newRootCmd().Execute(); err != nil {
		// cobra has already printed the error.
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var showVersion bool

	cmd := &cobra.Command{
		Use:           "tasker",
		Short:         "Track tasks as git-bug entities",
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE: func(cmd *cobra.Command, args []string) error {
			if showVersion {
				fmt.Fprintf(cmd.OutOrStdout(), "tasker %s\n", version)
				return nil
			}
			return cmd.Help()
		},
	}

	cmd.PersistentFlags().StringVar(&colorMode, "color", "auto",
		`when to colorize output: "auto", "always" or "never"`)
	cmd.Flags().BoolVar(&showVersion, "version", false, "print the tasker version and exit")

	return cmd
}
