package cli

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/task"
)

// StubEditor replaces the terminal check and the editor run for one test, so
// `tasker edit` with no flags can be driven without a terminal or a shell.
func StubEditor(t testing.TB, isInteractive bool, run func(dir, text string) (string, error)) {
	t.Helper()
	oldInteractive, oldRun := interactive, runEditor
	t.Cleanup(func() { interactive, runEditor = oldInteractive, oldRun })
	interactive = func() bool { return isInteractive }
	runEditor = run
}

// GitBugRefs lists the git-bug refs of dir, one full name per line.
func GitBugRefs(t testing.TB, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "for-each-ref", "--format=%(refname)", "refs/bugs/", "refs/identities/", "refs/remotes/")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git for-each-ref: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// RunWithClipboard is Run with what the clipboard holds.
func RunWithClipboard(args []string, stdout, stderr io.Writer, dir string, c desktop.Content, err error) int {
	return runEnv(&env{dir: dir, stdout: stdout, stderr: stderr, clipboard: clipboardOf(c, err)}, args, nil)
}

// clipboardOf is a clipboard that holds c, or cannot be read.
func clipboardOf(c desktop.Content, err error) func(context.Context) (desktop.Content, error) {
	return func(context.Context) (desktop.Content, error) { return c, err }
}

// StubViewer replaces the system's viewer.
func StubViewer(t testing.TB, open func([]task.FileContent) error) {
	t.Helper()
	old := openFiles
	t.Cleanup(func() { openFiles = old })
	openFiles = open
}

// RunOnTerminals is Run with stdin given, and whether stdin and stdout count
// as terminals.
func RunOnTerminals(args []string, stdin io.Reader, stdout, stderr io.Writer, dir string, stdinIs, stdoutIs bool) int {
	return runEnv(&env{
		dir: dir, stdout: stdout, stderr: stderr,
		stdinTerminal: func(io.Reader) bool { return stdinIs },
		terminal:      func(w io.Writer) bool { return stdoutIs && w == stdout },
	}, args, stdin)
}
