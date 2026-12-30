package testrepo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// On Windows, which ignores a folder's mode, it is the read-only file that
// could stop the removal.
func TestRemoveAllRemovesAReadOnlyTree(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root removes a read-only tree anyway")
	}

	root := filepath.Join(t.TempDir(), "tree")
	ro := filepath.Join(root, "sub", "ro")
	if err := os.MkdirAll(ro, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ro, "f"), []byte("x"), 0o444); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{ro, filepath.Dir(ro)} {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}

	removeAll(root)
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("tree still there: %v", err)
	}
}

// Main moves HOME, where the go tool would look for its env file.
func TestMainKeepsTheGoEnvFile(t *testing.T) {
	t.Parallel()

	out, err := exec.Command("go", "env", "GOENV").Output()
	if err != nil {
		t.Skip("no go tool:", err)
	}
	if got := strings.TrimSpace(string(out)); got == "" || strings.HasPrefix(got, home) {
		t.Errorf("GOENV = %q, under the temporary home %q", got, home)
	}
}

// Neither New nor a git init of a test's own copies git's sample hooks.
func TestRepositoriesHaveNoSampleHooks(t *testing.T) {
	t.Parallel()
	other := t.TempDir()
	git(t, other, "init", "--quiet")
	for _, dir := range []string{New(t), other} {
		if _, err := os.Stat(filepath.Join(dir, ".git", "hooks")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("hooks in %s: %v, want none", dir, err)
		}
	}
}

// Starting git takes about 0.1 s on Windows, and nearly every test makes a
// repository. Not parallel: it changes PATH.
func TestNewStartsNoGit(t *testing.T) {
	New(t) // the first one prepares what the others are copied from
	t.Setenv("PATH", "")

	for name, dir := range map[string]string{"New": New(t), "NewBare": NewBare(t)} {
		if _, err := os.Stat(filepath.Join(dir, ".git", "HEAD")); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Only New's repository has an identity, and a change to one repository stays
// out of the next.
func TestReposAreSeparate(t *testing.T) {
	t.Parallel()

	first := New(t)
	git(t, first, "config", "user.name", "Somebody Else")
	git(t, first, "commit", "--allow-empty", "--quiet", "-m", "only here")
	second := New(t)
	if got := output(t, second, "config", "user.name"); got != "Test User" {
		t.Errorf("user.name = %q, want Test User", got)
	}
	if got := output(t, second, "for-each-ref"); got != "" {
		t.Errorf("a new repository has refs: %s", got)
	}
	if got := output(t, NewBare(t), "config", "--local", "--default", "", "user.name"); got != "" {
		t.Errorf("NewBare has user.name %q", got)
	}
}
