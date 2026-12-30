package cli

import (
	"bytes"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	xansi "github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/testrepo"
)

// These tests are in-package because the question they ask — what tasker does
// when its output *is* a terminal — cannot be asked from outside: a test writes
// to a buffer, so the real answer is always "no colour". env's terminal seam
// is what lets the terminal case be stated at all, and with it the two
// overrides a reader relies on, --color=never and NO_COLOR.

// clearNoColor guarantees NO_COLOR is unset for the duration of one test,
// whatever a developer's own environment holds, and restores whatever it was
// afterward. t.Setenv alone cannot unset a variable, so it is used only to
// capture and schedule the restore; os.Unsetenv does the actual clearing.
func clearNoColor(t *testing.T) {
	t.Helper()

	t.Setenv("NO_COLOR", "")
	if err := os.Unsetenv("NO_COLOR"); err != nil {
		t.Fatal(err)
	}
}

// terminals is an env.terminal for which exactly the given writers are
// terminals.
func terminals(ws ...io.Writer) func(io.Writer) bool {
	return func(w io.Writer) bool { return slices.Contains(ws, w) }
}

// runAs is Run over e, which holds the seams the test sets.
func runAs(e *env, args []string, stdout, stderr io.Writer, dir string) int {
	e.dir, e.stdout, e.stderr = dir, stdout, stderr
	return runEnv(e, args, nil)
}

// seedForce builds a story with a task and an open subtask beneath it, and
// returns the ref of the task: closing it is refused unless --force is given,
// which is the one refusal tasker prints as a block on stderr.
func seedForce(t *testing.T, dir string) string {
	t.Helper()

	story := colorRef(t, runColor(t, dir, "new", "Build authentication"))
	task := colorRef(t, runColor(t, dir, "add", story, "Add login"))
	colorRef(t, runColor(t, dir, "add", task, "Write the form"))
	return task
}

// runColor runs one command with plain buffers and fails on a non-zero status.
func runColor(t *testing.T, dir string, args ...string) string {
	t.Helper()

	var out, errOut bytes.Buffer
	if code := Run(args, &out, &errOut, dir); code != 0 {
		t.Fatalf("tasker %s: exit %d\n%s%s", strings.Join(args, " "), code, out.String(), errOut.String())
	}
	return out.String()
}

// colorRef pulls the ref out of a "Task <ref> created" headline.
func colorRef(t *testing.T, out string) string {
	t.Helper()

	fields := strings.Fields(out)
	if len(fields) < 2 || fields[0] != "Task" {
		t.Fatalf("no headline in %q", out)
	}
	return fields[1]
}

// The refusal block goes to stderr, so whether it is painted is stderr's
// question. Deciding it by looking at stdout puts escape sequences into a file
// a reader redirected stderr into, on the grounds that some other stream was a
// terminal.
func TestARefusalIsPaintedForTheStreamItIsPrintedOn(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ref := seedForce(t, dir)

	var out, errOut bytes.Buffer

	if code := runAs(&env{terminal: terminals(&out)}, []string{"done", ref}, &out, &errOut, dir); code != 1 {
		t.Fatalf("exit %d, want 1\n%s%s", code, out.String(), errOut.String())
	}
	if errOut.String() == "" {
		t.Fatal("stderr is empty, want the refusal")
	}
	if strings.Contains(errOut.String(), "\x1b") {
		t.Errorf("stderr is painted though it is not a terminal:\n%q", errOut.String())
	}
}

// The same block on a terminal stderr is painted, whatever stdout is: the
// decision follows the stream both ways round.
func TestARefusalOnATerminalStderrIsPainted(t *testing.T) {
	clearNoColor(t)
	dir := testrepo.New(t)
	ref := seedForce(t, dir)

	var out, errOut bytes.Buffer

	if code := runAs(&env{terminal: terminals(&errOut)}, []string{"done", ref}, &out, &errOut, dir); code != 1 {
		t.Fatalf("exit %d, want 1\n%s%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(errOut.String(), "\x1b") {
		t.Errorf("stderr is not painted though it is a terminal:\n%q", errOut.String())
	}
}

// --color=never is the reader's override: a terminal is painted by default, and
// this is how that default is refused.
func TestColorNeverLeavesATerminalUnpainted(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedForce(t, dir)

	var out, errOut bytes.Buffer

	if code := runAs(&env{terminal: terminals(&out, &errOut)}, []string{"--color=never", "list"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if strings.Contains(out.String(), "\x1b") {
		t.Errorf("--color=never still painted the list:\n%q", out.String())
	}
}

// NO_COLOR is the same override spelled the way the environment spells it, and
// it is honoured however it is set: the convention is that the variable being
// present is the whole signal, empty or not.
func TestNoColorLeavesATerminalUnpainted(t *testing.T) {
	dir := testrepo.New(t)
	seedForce(t, dir)

	for _, value := range []string{"", "1"} {
		t.Setenv("NO_COLOR", value)

		var out, errOut bytes.Buffer

		if code := runAs(&env{terminal: terminals(&out, &errOut)}, []string{"list"}, &out, &errOut, dir); code != 0 {
			t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
		}
		if strings.Contains(out.String(), "\x1b") {
			t.Errorf("NO_COLOR=%q still painted the list:\n%q", value, out.String())
		}
	}
}

// Without an override a terminal is painted, which is what makes the two tests
// above say something: an unpainted terminal is the default nowhere.
func TestATerminalIsPaintedByDefault(t *testing.T) {
	clearNoColor(t)
	dir := testrepo.New(t)
	seedForce(t, dir)

	var out, errOut bytes.Buffer

	if code := runAs(&env{terminal: terminals(&out, &errOut)}, []string{"list"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "\x1b") {
		t.Errorf("a terminal list is not painted:\n%q", out.String())
	}
}

// f6: the prefix of an error is red, whichever stream stdout is.
func TestAnErrorsPrefixIsRed(t *testing.T) {
	clearNoColor(t)
	dir := testrepo.New(t)
	const plainErr = `tasker: no task matching "zz9"`

	var out, errOut bytes.Buffer
	if code := runAs(&env{terminal: terminals(&errOut)}, []string{"view", "zz9"}, &out, &errOut, dir); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if got := errOut.String(); !strings.HasPrefix(got, "\x1b[31mtasker:\x1b[") || strings.Count(got, "\x1b") != 2 {
		t.Errorf("stderr = %q, want a red prefix alone", got)
	}
	if got := xansi.Strip(errOut.String()); !strings.HasPrefix(got, plainErr) {
		t.Errorf("stderr = %q, want it to start %q", got, plainErr)
	}

	errOut.Reset()
	runAs(&env{terminal: terminals(&errOut)}, []string{"--color=never", "view", "zz9"}, &out, &errOut, dir)
	if got := errOut.String(); !strings.HasPrefix(got, plainErr) {
		t.Errorf("--color=never: stderr = %q", got)
	}
}

// b5: help has bold headings and cyan commands and flags, and says the same as
// it does plain.
func TestHelpIsPainted(t *testing.T) {
	t.Parallel()

	const bold, cyan = "\x1b[1m", "\x1b[36m"
	help := func(args ...string) string {
		t.Helper()
		return runColor(t, t.TempDir(), args...)
	}
	for _, cmd := range [][]string{{}, {"todo"}, {"cat"}, {"search"}, {"completion", "bash"}, {"sync"}} {
		plain := help(append(slices.Clone(cmd), "--help")...)
		painted := help(append(slices.Clone(cmd), "--help", "--color=always")...)
		if strings.Contains(plain, "\x1b") {
			t.Errorf("%v: painted into a buffer:\n%q", cmd, plain)
		}
		if got := xansi.Strip(painted); got != plain {
			t.Errorf("%v: painted help says\n%s\nwant\n%s", cmd, got, plain)
		}
		if viaHelp := help(append([]string{"--color=always", "help"}, cmd...)...); viaHelp != painted {
			t.Errorf("%v: tasker help prints\n%q\nwant\n%q", cmd, viaHelp, painted)
		}
	}
	for _, c := range []struct {
		cmd  string
		want []string
	}{
		{"", []string{bold + "Usage:", bold + "Available Commands:", bold + "Flags:",
			"\n  " + cyan + "tasker", "\n  " + cyan + "add\x1b", "\n  " + cyan + "-V\x1b", " " + cyan + "--version\x1b"}},
		{"todo", []string{bold + "Global Flags:", "\n  " + cyan + "tasker todo\x1b", "\n      " + cyan + "--scope\x1b"}},
	} {
		got := help(strings.Fields("--color=always " + c.cmd + " --help")...)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%q: help lacks %q:\n%q", c.cmd, w, got)
			}
		}
	}
	// The text before the usage stays as it is.
	if got := help("--color=always", "todo", "--help"); !strings.HasPrefix(got, "Add the todo label, or todo/<scope> with --scope,") {
		t.Errorf("help starts %q", got[:60])
	}
}

// j2: parsing stops at a mistyped flag or command, and --color counts all the
// same, wherever it stands.
func TestColorCountsAfterAMistake(t *testing.T) {
	clearNoColor(t)
	var out, errOut bytes.Buffer
	for _, tt := range []struct {
		args  []string
		plain bool
	}{
		{[]string{"list", "--al", "--color=never"}, true},
		{[]string{"list", "--al", "--color", "never"}, true},
		{[]string{"lst", "--color=never"}, true},
		{[]string{"list", "--al", "--color=never", "--color=always"}, false},
		{[]string{"--color=always", "list", "--al", "--color=never"}, true},
		{[]string{"list", "--al", "--color=nevr"}, false},
		{[]string{"list", "--al", "--color"}, false},
		{[]string{"list", "--al", "--", "--color=never"}, false},
	} {
		errOut.Reset()
		if code := runAs(&env{terminal: terminals(&errOut)}, tt.args, &out, &errOut, t.TempDir()); code != 1 {
			t.Errorf("%q: exit %d, want 1", tt.args, code)
		}
		if got := errOut.String(); strings.Contains(got, "\x1b") == tt.plain || !strings.Contains(got, "tasker:") {
			t.Errorf("%q: stderr = %q, want it plain: %v", tt.args, got, tt.plain)
		}
	}
}
