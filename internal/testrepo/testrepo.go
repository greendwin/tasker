// Package testrepo creates throwaway git repositories for tests.
//
// TASKER_TEST_STORAGE=board runs a suite on the board storage: every
// repository New and NewBare create has tasker.storage=board set.
package testrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// BoardStorage reports whether the tests run on the board storage
// (TASKER_TEST_STORAGE=board); New and NewBare then set tasker.storage=board.
func BoardStorage() bool {
	return os.Getenv("TASKER_TEST_STORAGE") == "board"
}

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
	if BoardStorage() {
		git(t, dir, "config", "tasker.storage", "board")
	}
	return dir
}

// WriteCount is how many separate writes built task id, on either storage:
// the commits of refs/bugs/<id> on the old one, the nodes in the task's
// nodes/ folder of refs/tasker/data on the board.
func WriteCount(t *testing.T, dir, id string) int {
	t.Helper()

	if !BoardStorage() {
		out := output(t, dir, "rev-list", "--count", "refs/bugs/"+id)
		n, err := strconv.Atoi(out)
		if err != nil {
			t.Fatalf("parsing %q: %v", out, err)
		}
		return n
	}
	out := output(t, dir, "ls-tree", "refs/tasker/data:"+boardPath(t, id)+"/nodes")
	if out == "" {
		return 0
	}
	return len(strings.Split(out, "\n"))
}

// TaskStored reports whether task id is still in storage: refs/bugs/<id> on
// the old one, its folder in refs/tasker/data on the board.
func TaskStored(t *testing.T, dir, id string) bool {
	t.Helper()

	var cmd *exec.Cmd
	if BoardStorage() {
		cmd = exec.Command("git", "cat-file", "-e", "refs/tasker/data:"+boardPath(t, id))
	} else {
		cmd = exec.Command("git", "show-ref", "--verify", "--quiet", "refs/bugs/"+id)
	}
	cmd.Dir = dir
	return cmd.Run() == nil
}

// boardPath is task id's folder in the board tree: bugs/<id[0:2]>/<id>.
func boardPath(t *testing.T, id string) string {
	t.Helper()
	if len(id) < 2 {
		t.Fatalf("task id %q is too short to have a board folder", id)
	}
	return "bugs/" + id[:2] + "/" + id
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
}

// output runs git and returns its trimmed standard output.
func output(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v in %s: %v", args, dir, err)
	}
	return strings.TrimSpace(string(out))
}
