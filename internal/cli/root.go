// Package cli assembles the tasker command tree.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/tui"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
)

// env is everything a command needs from the outside world: where to read the
// repository from and where to write. Holding it per Run, rather than in
// package-level variables, is what lets tests run commands concurrently and
// without touching process globals.
type env struct {
	dir    string
	stdout io.Writer
	stderr io.Writer
	// colorMode is the value of the --color flag: auto, always or never.
	colorMode string
	// onOpen, when set, is given each app a command opens before it is
	// used, so a test can set the app's failure seams. Tests only.
	onOpen func(a *app.App)
	// appOpen, when set, opens the board instead of app.Open, so a test can
	// make opening fail. Tests only.
	appOpen func(dir string) (*app.App, error)
	// terminal and stdinTerminal, when set, answer isTerminal and
	// stdinIsTerminal: a test writes to a buffer and reads from one, so the
	// terminal case is one no test could otherwise reach. Tests only.
	terminal      func(w io.Writer) bool
	stdinTerminal func(r io.Reader) bool
	// syncBoard runs a sync instead of app.Sync, and tuiProgram the TUI
	// instead of tui.Run, when set. Tests only.
	syncBoard  func(dir string, o gitbug.SyncOptions) (gitbug.SyncResult, error)
	tuiProgram func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error
	// clipboard, when set, is read instead of desktop.ReadClipboard. Tests only.
	clipboard func(ctx context.Context) (desktop.Content, error)
	// stopNotice, when set, replaces stopNoticeAfter. Tests only.
	stopNotice time.Duration
	// opened is the app the command opened last; Run reads its board for
	// the unreadable-task warnings once the command is done.
	opened *app.App
	// tuiRan is set once the TUI has started: its status bar already showed
	// the unreadable tasks, so they are not warned about again.
	tuiRan bool
	// noTicketHint leaves out the hint at git-bug tickets not on the board:
	// upgrade, which imports them, sets it.
	noTicketHint bool
}

// open is app.Open(e.dir), or appOpen when set, handed to onOpen when one is
// set.
func (e *env) open() (*app.App, error) {
	if e.appOpen != nil {
		return e.opening(e.appOpen)
	}
	return e.opening(app.Open)
}

// openWatching is open for the app that also watches the board for changes.
func (e *env) openWatching() (*app.App, error) {
	return e.opening(app.OpenWatching)
}

func (e *env) opening(open func(dir string) (*app.App, error)) (*app.App, error) {
	a, err := open(e.dir)
	if err != nil {
		return a, err
	}
	e.opened = a
	if e.onOpen != nil {
		e.onOpen(a)
	}
	return a, nil
}

// warnUnreadable prints the warnings about the tasks the board could not read,
// once per run, from the app the command opened, then the hint at git-bug
// tickets not on the board. It prints nothing after the TUI ran, however the
// TUI ended.
func (e *env) warnUnreadable() {
	if e.opened == nil || e.tuiRan {
		return
	}
	for _, w := range render.UnreadableWarnings(e.opened.Board()) {
		printWarning(e, w)
	}
	if e.noTicketHint {
		return
	}
	st := render.NewStyles(e.colorFor(e.stderr))
	if h := hintText(e.opened.UnimportedTickets(), st); h != "" {
		fmt.Fprintln(e.stderr, h) // a hint, not a warning
	}
}

// hintText is the hint at the n git-bug tickets not on the board, or "" for
// none.
func hintText(n int, st render.Styles) string {
	upgrade := st.Command("tasker upgrade")
	switch {
	case n == 1:
		return "tasker: 1 git-bug ticket is not on the board; " + upgrade + " imports it."
	case n > 1:
		return fmt.Sprintf("tasker: %d git-bug tickets are not on the board; %s imports them.", n, upgrade)
	}
	return ""
}

// command runs fn as one user command on a: the board is healed, then fn's
// writes become one commit named by the summary fn returns. A warning the
// command raised is printed to stderr, after fn's own output, whether or not
// the command failed. Ctrl+C after the command's first write lets it finish,
// and then ends tasker with the signal's status; an error of the command is
// still the one reported.
func (e *env) command(a *app.App, fn func() (render.Summary, error)) error {
	restore := interrupt.CallerExits()
	warning, err := a.Command(fn)
	restore()
	if warning != "" {
		printWarning(e, warning)
	}
	if sig := interrupt.Left(); sig != nil {
		if err == nil {
			err = errors.New("tasker: interrupted after the write finished")
		}
		return &exitStatusError{code: interrupt.ExitStatus(sig), err: err}
	}
	return err
}

// printWarning is a warning on stderr, behind "tasker: warning:" in the
// warning colour. A text that starts with "tasker: ", as an error does, loses
// that.
func printWarning(e *env, w string) {
	st := render.NewStyles(e.colorFor(e.stderr))
	fmt.Fprintln(e.stderr, st.Warn("tasker: warning:"), strings.TrimPrefix(w, "tasker: "))
}

// printError is an error on stderr, its "tasker:" in the error colour and the
// commands it tells to run in theirs.
func printError(e *env, err error) {
	st := render.NewStyles(e.colorFor(e.stderr))
	fmt.Fprintln(e.stderr, st.Error("tasker:"), paintCommands(message(err), st))
}

// isTerminal reports whether w is a terminal.
func (e *env) isTerminal(w io.Writer) bool {
	if e.terminal != nil {
		return e.terminal(w)
	}
	f, ok := w.(*os.File)
	return ok && isatty.IsTerminal(f.Fd())
}

// stdinIsTerminal reports whether r, a command's stdin, is a terminal:
// someone is there to answer a question. Under mintty (Git Bash on Windows)
// the terminal is a Cygwin pty, which reads lines like any other.
func (e *env) stdinIsTerminal(r io.Reader) bool {
	if e.stdinTerminal != nil {
		return e.stdinTerminal(r)
	}
	f, ok := r.(*os.File)
	return ok && (isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd()))
}

// colorFor reports whether this run paints what it writes to w. "auto" means w
// is a terminal with NO_COLOR unset, which under test is never true: a test
// writes to a buffer, so its expected bytes carry no escape sequence.
//
// The stream is the argument because stdout and stderr are redirected apart:
// output piped into a file while the refusals stay on the screen is the usual
// case, and each has to be painted for where it lands.
func (e *env) colorFor(w io.Writer) bool {
	switch e.colorMode {
	case "always":
		return true
	case "never":
		return false
	}
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	return e.isTerminal(w)
}

// color is colorFor the stream most output goes to.
func (e *env) color() bool { return e.colorFor(e.stdout) }

// Execute runs the tasker command tree against the real process and exits with
// its status.
func Execute() {
	// mcp-tasker's completion files call tasker with this set and evaluate
	// what it prints, in shells that have not loaded the new completion.
	if os.Getenv("_TASKER_COMPLETE") != "" {
		return
	}
	dir, err := os.Getwd()
	if err != nil {
		printError(&env{stderr: os.Stderr}, err)
		os.Exit(1)
	}
	os.Exit(Run(os.Args[1:], os.Stdout, os.Stderr, dir))
}

// Run executes one tasker invocation with its streams and working directory
// injected, and returns the process exit status. It is the entry point every
// command test calls.
func Run(args []string, stdout, stderr io.Writer, dir string) int {
	return runWith(args, nil, stdout, stderr, dir)
}

// runWith is Run with stdin given; nil leaves it the process's own.
func runWith(args []string, stdin io.Reader, stdout, stderr io.Writer, dir string) int {
	return runEnv(&env{dir: dir, stdout: stdout, stderr: stderr}, args, stdin)
}

// exitStatusError is a failure that ends tasker with code instead of 1, such
// as 130 for a command Ctrl+C stopped.
type exitStatusError struct {
	code int
	err  error
}

func (e *exitStatusError) Error() string { return e.err.Error() }
func (e *exitStatusError) Unwrap() error { return e.err }

// runEnv is runWith over a prepared env, so a test can set its seams.
func runEnv(e *env, args []string, stdin io.Reader) int {
	stdout, stderr := e.stdout, e.stderr

	cmd := newRootCmd(e)
	cmd.SetArgs(args)
	if stdin != nil {
		cmd.SetIn(stdin)
	}
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	addCompletionInstall(e, cmd)
	paintHelp(e, cmd)

	err := cmd.Execute()
	// The warnings come last: after the command's own output and, when it
	// failed, after the error line.
	defer e.warnUnreadable()
	if err != nil {
		e.colorMode = colorArg(args)
		// A command that printed its own refusal has already said everything
		// there is to say; the one-line form would only repeat part of it.
		if errors.Is(err, errRefused) {
			return 1
		}
		printError(e, err)
		var st *exitStatusError
		if errors.As(err, &st) {
			return st.code
		}
		return 1
	}
	return 0
}

// colorArg is the last --color of args, "auto" if there is none. An error
// goes by it, as cobra stops reading at a mistake before the flag.
func colorArg(args []string) string {
	mode := "auto"
	for i, arg := range args {
		if arg == "--" {
			break
		}
		if v, ok := strings.CutPrefix(arg, "--color="); ok {
			mode = v
		} else if arg == "--color" && i+1 < len(args) {
			mode = args[i+1]
		}
	}
	return mode
}

// message is an error as tasker reports it. The lower layers already prefix
// their errors with "tasker: " so that they read correctly when wrapped; the
// prefix is stripped here because printError adds it back exactly once.
func message(err error) string {
	return strings.TrimPrefix(err.Error(), "tasker: ")
}

func newRootCmd(e *env) *cobra.Command {
	var showVersion bool

	cmd := &cobra.Command{
		Use:   "tasker",
		Short: "Track tasks in the current git repository",
		Long: "Track tasks in the repository you are working in.\n\n" +
			"Tasks are kept on the board, the one ref refs/tasker/data, so the task list\n" +
			"is versioned with the code and travels with a clone. Tasks nest as deep as\n" +
			"you need — a story, a task beneath it, subtasks beneath that — and a story\n" +
			"can be grouped under a category.\n\n" +
			"Each task is addressed by a short alias such as a1, by its id, by any\n" +
			"unambiguous prefix of its id, or as alias/id the way view prints it, which\n" +
			"is resolved by the id. Aliases are for typing: they are reused, so notes\n" +
			"meant to last should name a task by alias/id or by id. Labels beginning\n" +
			"\"t:\" are tasker's own and are never shown.\n\n" +
			"A parent is never closed for you: close it yourself once its work is done.\n" +
			"Work picked back up beneath a closed parent pulls it back to match.",
		SilenceUsage: true,
		// Run prints errors itself, with the one prefix tasker uses.
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			switch e.colorMode {
			case "auto", "always", "never":
				return nil
			default:
				return fmt.Errorf("invalid --color value %q: want \"auto\", \"always\" or \"never\"", e.colorMode)
			}
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if showVersion {
				fmt.Fprintf(e.stdout, "tasker %s\n", buildVersion())
				return nil
			}
			return cmd.Help()
		},
	}

	cmd.PersistentFlags().StringVar(&e.colorMode, "color", "auto",
		`when to colorize output: "auto", "always" or "never"`)
	completeFlag(cmd, "color", cobra.FixedCompletions([]cobra.Completion{"auto", "always", "never"}, noFileNames))
	// Hardly anything tasker takes is a file name.
	cmd.CompletionOptions.SetDefaultShellCompDirective(noFileNames)
	cmd.Flags().BoolVarP(&showVersion, "version", "V", false, "print the tasker version and exit")

	cmd.AddCommand(newListCmd(e))
	cmd.AddCommand(newSearchCmd(e))
	cmd.AddCommand(newViewCmd(e))
	cmd.AddCommand(newJournalCmd(e))
	cmd.AddCommand(newNewCmd(e))
	cmd.AddCommand(newAddCmd(e))
	cmd.AddCommand(newEditCmd(e))
	cmd.AddCommand(newLabelCmd(e))
	cmd.AddCommand(newCommentCmd(e))
	cmd.AddCommand(newAttachCmd(e))
	cmd.AddCommand(newFilesCmd(e))
	cmd.AddCommand(newCleanupCmd(e))
	cmd.AddCommand(newTodoCmd(e))
	cmd.AddCommand(newUntodoCmd(e))
	cmd.AddCommand(newCatCmd(e))
	cmd.AddCommand(newMoveCmd(e))
	cmd.AddCommand(newOrderCmd(e))
	cmd.AddCommand(newTUICmd(e))
	cmd.AddCommand(newMcpCmd(e))
	cmd.AddCommand(newUpgradeCmd(e))
	cmd.AddCommand(newSyncCmd(e))
	cmd.AddCommand(newVersionCmd(e))
	for _, status := range newStatusCmds(e) {
		cmd.AddCommand(status)
	}

	return cmd
}
