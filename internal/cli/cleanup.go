package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/render"
)

func newCleanupCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "cleanup",
		Short: "Show what takes the space on this machine",
		Long: "Show what the board and its files take in git, by type, and the largest files.\n" +
			"It only reports, and never contacts a remote.\n\n" +
			"Sizes are what git takes on disk, compressed. Content on several tasks counts once.",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) (err error) {
			a, err := e.open()
			if err != nil {
				return err
			}
			defer func() {
				if cerr := a.Close(); err == nil {
					err = cerr
				}
			}()
			r, err := a.CleanupReport()
			if err != nil {
				return err
			}
			fmt.Fprint(e.stdout, render.CleanupReport(r, render.Options{Color: e.color()}))
			return nil
		},
	}
}
