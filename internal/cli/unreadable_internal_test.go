package cli

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
	"github.com/greendwin/tasker/internal/tui"
)

// TestNoUnreadableWarningsAfterTheTUI: the TUI's status bar already showed the
// unreadable tasks, so a TUI that started and then returned cleanly leaves no
// warning behind. The error path is TestTUIStartedSilencesWarnings.
func TestNoUnreadableWarningsAfterTheTUI(t *testing.T) {
	dir := testrepo.New(t)
	id := seedApp(t, dir, func(a *app.App) string { return mustCreate(t, a, "Story P", "").ID })
	testrepo.MakeNewer(t, dir, id)

	// The control: any other command on this board does warn.
	var ctlOut, ctlErr bytes.Buffer
	if code := Run([]string{"--color", "never", "list"}, &ctlOut, &ctlErr, dir); code != 0 || ctlErr.Len() == 0 {
		t.Fatalf("control: list exit %d, stderr %q, want a warning", code, ctlErr.String())
	}

	prev := runTUIProgram
	t.Cleanup(func() { runTUIProgram = prev })
	runTUIProgram = func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
		o.Started()
		return nil
	}

	var out, errOut bytes.Buffer
	asTerminal(t, &out)
	if code := Run([]string{"--color", "never", "tui"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d; stderr %q", code, errOut.String())
	}
	if errOut.Len() != 0 {
		t.Errorf("warned after the TUI: %q", errOut.String())
	}
}

// TestTUINeedsATerminalError: the refusal is an error value like the others,
// starting with "tasker: ".
func TestTUINeedsATerminalError(t *testing.T) {
	t.Parallel()

	e := &env{dir: t.TempDir(), stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, colorMode: "never"}
	err := runTUI(e)
	if err == nil || err.Error() != "tasker: tui needs a terminal" {
		t.Errorf("runTUI err = %v, want %q", err, "tasker: tui needs a terminal")
	}
}

// TestTUIStartFailureStillWarns: a TUI that fails before it starts never
// showed its status bar, so Run still prints the unreadable warning, once.
func TestTUIStartFailureStillWarns(t *testing.T) {
	dir := testrepo.New(t)
	id := seedApp(t, dir, func(a *app.App) string { return mustCreate(t, a, "Story P", "").ID })
	testrepo.MakeNewer(t, dir, id)

	prev := runTUIProgram
	t.Cleanup(func() { runTUIProgram = prev })
	runTUIProgram = func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
		return errors.New("tasker: could not open the terminal")
	}

	var out, errOut bytes.Buffer
	asTerminal(t, &out)
	if code := Run([]string{"--color", "never", "tui"}, &out, &errOut, dir); code != 1 {
		t.Fatalf("exit %d, want 1; stderr %q", code, errOut.String())
	}
	want := "tasker: warning: 1 task needs a newer tasker"
	if n := strings.Count(errOut.String(), want); n != 1 {
		t.Errorf("stderr holds the warning %d times, want once:\n%s", n, errOut.String())
	}
}

// TestTUIStartedSilencesWarnings: once the TUI has started, its status bar
// showed the unreadable tasks, so a later error prints no warning.
func TestTUIStartedSilencesWarnings(t *testing.T) {
	dir := testrepo.New(t)
	id := seedApp(t, dir, func(a *app.App) string { return mustCreate(t, a, "Story P", "").ID })
	testrepo.MakeNewer(t, dir, id)

	prev := runTUIProgram
	t.Cleanup(func() { runTUIProgram = prev })
	runTUIProgram = func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
		o.Started()
		return errors.New("tasker: lost the terminal")
	}

	var out, errOut bytes.Buffer
	asTerminal(t, &out)
	Run([]string{"--color", "never", "tui"}, &out, &errOut, dir)
	if strings.Contains(errOut.String(), "warning") {
		t.Errorf("warned after the TUI started:\n%s", errOut.String())
	}
}

// TestTUIStartsWithTheHint: the hint at git-bug tickets not on the board goes
// to the TUI as its start-up warning, and not to stderr after it.
func TestTUIStartsWithTheHint(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "One", "")

	var got string
	prev := runTUIProgram
	t.Cleanup(func() { runTUIProgram = prev })
	runTUIProgram = func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
		got = o.Warning
		o.Started()
		return nil
	}

	var out, errOut bytes.Buffer
	asTerminal(t, &out)
	if code := Run([]string{"--color", "never", "tui"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d; stderr %q", code, errOut.String())
	}
	if want := "tasker: 1 git-bug ticket is not on the board; tasker upgrade imports it."; got != want {
		t.Errorf("Options.Warning = %q, want %q", got, want)
	}
	if errOut.Len() != 0 {
		t.Errorf("stderr after the TUI: %q", errOut.String())
	}
}

// Every warning has the same coloured prefix; a hint has none.
func TestPrintWarningColoursThePrefix(t *testing.T) {
	t.Parallel()

	e, _ := testEnv("", nil)
	e.colorMode = "always"
	printWarning(e, "one")
	printWarning(e, "tasker: two")
	want := "\x1b[93mtasker: warning:\x1b[0m one\n\x1b[93mtasker: warning:\x1b[0m two\n"
	if got := e.stderr.(*bytes.Buffer).String(); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}
