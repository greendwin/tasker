package gitbug

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// newRemote makes an empty bare repository to sync against.
func newRemote(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "--bare")
	return dir
}

// newClone makes a repository whose origin is remote.
func newClone(t *testing.T, remote string) string {
	t.Helper()
	dir := testrepo.New(t)
	runGit(t, dir, "remote", "add", "origin", remote)
	return dir
}

// writeTask creates a task in the board at dir and returns its id.
func writeTask(t *testing.T, dir, title string) string {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	id, err := r.Create(title, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// editTask retitles a task in the board at dir.
func editTask(t *testing.T, dir, id, title string) {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	if err := r.SetTitle(id, title); err != nil {
		t.Fatal(err)
	}
}

// refOf is the hash name resolves to in dir, "" when it does not exist.
func refOf(t *testing.T, dir, name string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "--verify", "--quiet", name)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
			return ""
		}
		t.Fatalf("git rev-parse %s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}
