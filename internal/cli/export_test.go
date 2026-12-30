package cli

import (
	"context"
	"os/exec"
	"strings"
	"testing"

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

// StubClipboard replaces what `tasker attach` without a file reads.
func StubClipboard(t testing.TB, read func() ([]byte, error)) {
	t.Helper()
	old := readClipboard
	t.Cleanup(func() { readClipboard = old })
	readClipboard = func(context.Context) ([]byte, error) { return read() }
}

// StubViewer replaces the system's viewer.
func StubViewer(t testing.TB, open func([]task.ImageFile) error) {
	t.Helper()
	old := openImages
	t.Cleanup(func() { openImages = old })
	openImages = open
}
