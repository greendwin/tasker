package testrepo

import (
	"path/filepath"
	"testing"
)

// New returns the working directory as git prints it, which tests compare
// with paths tasker gets from git. On Windows this relies on
// filepath.EvalSymlinks expanding 8.3 short names (C:\Users\RUNNER~1), which
// Go does but does not document.
func TestNewReturnsThePathGitPrints(t *testing.T) {
	dir := New(t)

	got := filepath.FromSlash(output(t, dir, "rev-parse", "--show-toplevel"))
	if got != dir {
		t.Fatalf("New returned %q, git prints %q: if this is a Windows short name, "+
			"filepath.EvalSymlinks no longer expands 8.3 names and NewBare must "+
			"resolve them itself (GetLongPathName)", dir, got)
	}
}

// A deep temp path plus git's own folders can pass Windows' 260 characters.
func TestReposAllowLongPaths(t *testing.T) {
	t.Parallel()

	for name, dir := range map[string]string{"New": New(t), "NewBare": NewBare(t)} {
		if got := output(t, dir, "config", "--local", "core.longpaths"); got != "true" {
			t.Errorf("%s: core.longpaths = %q, want true", name, got)
		}
	}
}
