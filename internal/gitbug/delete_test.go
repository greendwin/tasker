package gitbug_test

import (
	"os/exec"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// n0: a task is pushed when some remote has a tracking ref for it.
func TestPushedSeesATrackingRef(t *testing.T) {
	if testrepo.BoardStorage() {
		t.Skip("the board storage has no remote tracking until sync")
	}
	dir := testrepo.New(t)
	git(t, dir, "remote", "add", "origin", t.TempDir())

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)
	id, err := r.Create("Build authentication", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	if pushed, err := r.Pushed(id); err != nil || pushed {
		t.Fatalf("Pushed = %v, %v; want false before any tracking ref", pushed, err)
	}
	git(t, dir, "update-ref", "refs/remotes/origin/bugs/"+id, "refs/bugs/"+id)
	if pushed, err := r.Pushed(id); err != nil || !pushed {
		t.Errorf("Pushed = %v, %v; want true", pushed, err)
	}
}

func TestRemoveDropsTheTask(t *testing.T) {
	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)
	id, err := r.Create("Build authentication", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	keep, err := r.Create("Keep me", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := r.Remove(id); err != nil {
		t.Fatal(err)
	}
	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 || snaps[0].ID != keep {
		t.Errorf("snapshots = %v, want only %s", snaps, keep)
	}
	if testrepo.TaskStored(t, dir, id) {
		t.Error("the removed task is still in storage")
	}
}
