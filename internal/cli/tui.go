package cli

import (
	"errors"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/tui"
)

// stdin is where the TUI reads keys from; a variable so tests can replace it.
var stdin io.Reader = os.Stdin

func newTUICmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "Browse the task tree full-screen",
		Long: "Show the task tree full-screen, with categories that fold and a detail\n" +
			"panel that tab toggles.\n\n" +
			"The view is read-only. It refreshes on its own when the tasks change,\n" +
			"including changes another tasker makes in another terminal or worktree.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTUI(e)
		},
	}
}

func runTUI(e *env) (err error) {
	if !isTerminal(e.stdout) {
		return errors.New("tui needs a terminal")
	}
	a, err := app.OpenWatching(e.dir)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()
	return tui.Run(tuiSource{a}, tui.Options{Color: e.color()}, stdin, e.stdout)
}
