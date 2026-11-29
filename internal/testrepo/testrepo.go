// Package testrepo creates throwaway git repositories for tests.
package testrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// New creates a temporary git repository with user.name and user.email set,
// and returns its working directory. The repository and every environment
// override are undone by t.Cleanup.
func New(t *testing.T) string {
	t.Helper()

	dir := NewBare(t)
	git(t, dir, "config", "user.name", "Test User")
	git(t, dir, "config", "user.email", "test@example.com")
	return dir
}

// NewBare is New without the identity configuration: the repository exists but
// no user.name or user.email can be found for it.
//
// Note that "bare" here means "without an identity", not a git bare repository:
// the returned directory does have a working tree.
func NewBare(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	// Keep the developer's own git configuration out of the test: go-git reads
	// the global config through the home directory, and the git binary reads it
	// through these variables too.
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)

	dir := t.TempDir()
	git(t, dir, "init", "--quiet")
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
}
