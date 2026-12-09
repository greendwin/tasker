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

// h9: on the board a task is pushed when the tracking board of a remote holds it.
func TestBoardPushedFromTrackingBoard(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("the tracking board is the board storage's")
	}
	dir := testrepo.New(t)
	git(t, dir, "remote", "add", "origin", t.TempDir())
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)
	a, err := r.Create("Pushed", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "update-ref", "refs/tasker/remotes/origin/data", "refs/tasker/data")
	b, err := r.Create("Local only", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	if pushed, err := r.Pushed(a); err != nil || !pushed {
		t.Errorf("Pushed(a) = %v, %v; want true", pushed, err)
	}
	if pushed, err := r.Pushed(b); err != nil || pushed {
		t.Errorf("Pushed(b) = %v, %v; want false", pushed, err)
	}
}

func TestBoardPushedNoTrackingBoard(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("the tracking board is the board storage's")
	}
	dir := testrepo.New(t)
	git(t, dir, "remote", "add", "origin", t.TempDir())
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)
	id, err := r.Create("Task", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if pushed, err := r.Pushed(id); err != nil || pushed {
		t.Errorf("Pushed = %v, %v; want false", pushed, err)
	}
}
