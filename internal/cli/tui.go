package cli

import (
	"errors"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/editor"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/tui"
)

// runTUIProgram runs the TUI; a variable so tests can make it fail.
var runTUIProgram = tui.Run

// stdin is where the TUI reads keys from; a variable so tests can replace it.
var stdin io.Reader = os.Stdin

func newTUICmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "Browse the task tree full-screen",
		Long: "Show the task tree full-screen and work on it: mark rows with space, change\n" +
			"status, create, edit, move and reorder tasks. Descriptions open in the\n" +
			"editor git uses. The view refreshes on its own when the tasks change,\n" +
			"including changes another tasker makes in another terminal or worktree.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTUI(e)
		},
	}
}

func runTUI(e *env) (err error) {
	if !isTerminal(e.stdout) {
		return errors.New("tasker: tui needs a terminal")
	}
	a, err := e.openWatching()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()
	argv, editorErr := editor.Command(e.dir)
	// tuiRan is set only once the TUI is up: one that fails to start never
	// showed its status bar, so Run still prints the unreadable warnings.
	o := tui.Options{Color: e.color(), Version: buildVersion(), Editor: argv, EditorErr: editorErr,
		Warning: hintText(a.UnimportedTickets()),
		Started: func() { e.tuiRan = true }}
	// bubbletea quits on SIGINT and SIGTERM after the running update and
	// restores the terminal; a hold must not exit before it.
	defer interrupt.CallerExits()()
	return runTUIProgram(tuiSource{a}, o, stdin, e.stdout)
}
