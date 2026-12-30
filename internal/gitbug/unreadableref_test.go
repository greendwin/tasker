package gitbug_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

// hideRef makes the board's ref unreadable, as it can be for a moment on
// Windows while another process replaces it, until show is called.
func hideRef(t *testing.T, dir string) (show func()) {
	t.Helper()
	ref := filepath.Join(dir, ".git", "refs", "tasker", "data")
	if err := os.Chmod(ref, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(ref); err == nil {
		t.Skip("a file of mode 0 can be read here: root, or Windows")
	}
	return func() { _ = os.Chmod(ref, 0o644) }
}

// A ref that cannot be read once stood for a board that does not exist: a
// read showed no tasks, and a new task replaced the whole board.
func TestUnreadableRefIsNotAnAbsentBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := create(t, dir, "A")
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	before := gitOut(t, dir, "rev-parse", boardData)

	show := hideRef(t, dir)
	if got, _, err := r.Snapshots(); err == nil {
		t.Errorf("Snapshots = %d tasks, want an error", len(got))
	}
	if _, err := r.Create("B", "", nil); err == nil || !strings.Contains(err.Error(), boardData) {
		t.Errorf("Create: %v, want an error that names %s", err, boardData)
	}
	if err := r.SetLabels(id, []string{"x"}, nil); err == nil || strings.Contains(err.Error(), "doesn't exist") {
		t.Errorf("SetLabels: %v, want an error about the ref", err)
	}
	if other, err := gitbug.Open(dir); err == nil {
		closeRepo(t, other)
		t.Error("Open took the board for an absent one")
	}
	show()
	if got := gitOut(t, dir, "rev-parse", boardData); got != before {
		t.Errorf("the board moved from %s to %s", before, got)
	}
}

func TestReadWaitsForAnUnreadableRef(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	create(t, dir, "A")
	r := openRepo(t, dir)
	defer closeRepo(t, r)

	show := hideRef(t, dir)
	time.AfterFunc(200*time.Millisecond, show)
	if got, _, err := r.Snapshots(); err != nil || len(got) != 1 {
		t.Errorf("Snapshots = %d tasks, %v; want 1", len(got), err)
	}
}
