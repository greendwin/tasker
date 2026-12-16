package cli

import (
	"os/exec"
	"strings"
	"testing"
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
