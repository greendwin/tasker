package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/editor"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/tui"
)

// stdin is where the TUI reads keys from; a variable so tests can replace it.
var stdin io.Reader = os.Stdin

// clipboardWait is how long the TUI waits for the clipboard. The program that
// holds it may hang, and the next file is read only after this one.
const clipboardWait = 30 * time.Second

var errClipboardSlow = errors.New("tasker: the clipboard did not answer")

// readTUIClipboard is readClipboard for the TUI, which does not wait for ever.
func (e *env) readTUIClipboard() ([]attachment.Prepared, error) {
	ctx, cancel := context.WithTimeout(context.Background(), clipboardWait)
	defer cancel()
	files, err := e.readClipboard(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, errClipboardSlow
	}
	return files, err
}

// herdrPaste is the name herdr makes up for the clipboard's image, which it
// pastes as a file.
var herdrPaste = regexp.MustCompile(`^herdr-paste-[0-9]+\.[A-Za-z0-9]+$`)

// readPasted is the files a paste names as tasker attach stores them: all of
// them, or the first error, which is desktop.ErrNotHere for paths of no files.
func readPasted(text string) ([]attachment.Prepared, error) {
	paths, err := desktop.PastedFiles(text)
	if err != nil {
		return nil, err
	}
	files, err := prepareFiles(paths, attachFlags{})
	for i := range files {
		if herdrPaste.MatchString(filepath.Base(paths[i])) {
			files[i].Name = ""
		}
	}
	return files, err
}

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
	if !e.isTerminal(e.stdout) {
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
	s := newTUISync(e)
	o.Sync = s.run
	o.Unsynced = func() (string, int) { return tuiUnsynced(e.dir) }
	o.ReadClipboard, o.ReadPasted, o.OpenImages = e.readTUIClipboard, readPasted, openFiles
	o.NewVersion = func() string { return newUpdateChecker(e.dir).Known() }
	// On SIGINT and SIGTERM bubbletea restores the terminal, and tui.Run then
	// waits for the running update; a hold must not exit before it.
	defer interrupt.CallerExits()()
	// The screen is closed by then. CallerExits still holds, so a signal the
	// TUI quit on does not cut the sync off while it stops.
	defer s.stop(e)
	run := tui.Run
	if e.tuiProgram != nil {
		run = e.tuiProgram
	}
	err = run(tuiSource{a}, o, stdin, e.stdout)
	var ended *tui.SignalError
	if errors.As(err, &ended) {
		return &exitStatusError{code: interrupt.ExitStatus(ended.Signal), err: err}
	}
	return err
}
