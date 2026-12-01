package cli

import "testing"

// StubEditor replaces the terminal check and the editor run for one test, so
// `tasker edit` with no flags can be driven without a terminal or a shell.
func StubEditor(t testing.TB, isInteractive bool, run func(dir, text string) (string, error)) {
	t.Helper()
	oldInteractive, oldRun := interactive, runEditor
	t.Cleanup(func() { interactive, runEditor = oldInteractive, oldRun })
	interactive = func() bool { return isInteractive }
	runEditor = run
}
