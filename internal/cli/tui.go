package cli

import (
	"errors"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/editor"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/render"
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
			"including changes another tasker makes in another terminal or worktree.\n\n" +
			"F5 shares the board as tasker sync does, in the background and without ever\n" +
			"asking for a password; the status bar counts what has not been sent.",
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
		Warning: hintText(a.UnimportedTickets(), render.NewStyles(false)),
		Started: func() { e.tuiRan = true }}
	s := newTUISync(e.dir)
	o.Sync = s.run
	o.Unsynced = func() (string, int) { return tuiUnsynced(e.dir) }
	o.NewVersion = func() tui.NewVersion { return tuiNewVersion(e.dir) }
	// bubbletea quits on SIGINT and SIGTERM after the running update and
	// restores the terminal; a hold must not exit before it.
	defer interrupt.CallerExits()()
	// The screen is closed by then. CallerExits still holds, so a signal the
	// TUI quit on does not cut the sync off while it stops.
	defer s.stop(e)
	err = runTUIProgram(tuiSource{a}, o, stdin, e.stdout)
	var ended *tui.SignalError
	if errors.As(err, &ended) {
		return &exitStatusError{code: interrupt.ExitStatus(ended.Signal), err: err}
	}
	return err
}
