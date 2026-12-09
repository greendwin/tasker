package cli_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// n0: move --delete removes an accidentally created task.
func TestMoveDeleteReportsAndRemoves(t *testing.T) {
	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "Story"), "created")
	c := refOf(t, mustRun(t, dir, "add", s, "Oops"), "added")

	out := mustRun(t, dir, "move", "--delete", c)

	if want := "Task " + c + " deleted\n"; !strings.HasPrefix(out, want) {
		t.Errorf("output = %q, want it to open with %q", out, want)
	}
	if !strings.Contains(out, "Story") {
		t.Errorf("the surviving parent is not drawn:\n%s", out)
	}
	if all := mustRun(t, dir, "list", "--all"); strings.Contains(all, "Oops") {
		t.Errorf("the task is still listed:\n%s", all)
	}
}

func TestMoveDeleteWithADestinationFails(t *testing.T) {
	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "Story"), "created")
	_, errOut, code := run(t, dir, "move", s, "--delete", "--root")
	if want := "tasker: give exactly one of --parent, --root, --cat, --no-cat or --delete\n"; code != 1 || errOut != want {
		t.Errorf("exit %d, stderr %q, want %q", code, errOut, want)
	}
}

func TestMoveDeleteWithSubtasksNeedsForce(t *testing.T) {
	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "Story"), "created")
	mustRun(t, dir, "add", s, "Child")
	_, errOut, code := run(t, dir, "move", "--delete", s)
	if want := "tasker: task " + s + " has 1 subtask; use --force to delete it too\n"; code != 1 || errOut != want {
		t.Errorf("exit %d, stderr %q, want %q", code, errOut, want)
	}
	mustRun(t, dir, "add", s, "Second")
	_, errOut, _ = run(t, dir, "move", "--delete", s)
	if want := "tasker: task " + s + " has 2 subtasks; use --force to delete them with it\n"; errOut != want {
		t.Errorf("stderr %q, want %q", errOut, want)
	}
}

// Review Focus 4: the child goes with its forced parent; naming it too is
// not an error.
func TestMoveDeleteParentAndChildTogether(t *testing.T) {
	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "Story"), "created")
	c := refOf(t, mustRun(t, dir, "add", s, "Child"), "added")
	mustRun(t, dir, "new", "Other")

	out := mustRun(t, dir, "move", "--delete", "--force", s, c)

	// u4: the child named alongside is reported too, after its parent.
	if want := "Task " + s + " deleted\nTask " + c + " deleted\n"; !strings.HasPrefix(out, want) {
		t.Errorf("output = %q, want it to open with %q", out, want)
	}
	all := mustRun(t, dir, "list", "--all")
	if strings.Contains(all, "Story") || strings.Contains(all, "Child") || !strings.Contains(all, "Other") {
		t.Errorf("board after delete:\n%s", all)
	}
}

// h9: a task the tracking board of a remote holds is already pushed.
func TestMoveDeleteRefusesTaskOnTrackingBoard(t *testing.T) {
	requireBoard(t)
	dir := testrepo.New(t)
	for _, args := range [][]string{
		{"remote", "add", "origin", t.TempDir()},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	a := refOf(t, mustRun(t, dir, "new", "Story"), "created")
	if out, err := exec.Command("git", "-C", dir, "update-ref", "refs/tasker/remotes/origin/data", "refs/tasker/data").CombinedOutput(); err != nil {
		t.Fatalf("update-ref: %v\n%s", err, out)
	}

	_, errOut, code := run(t, dir, "move", "--delete", a)
	if want := "tasker: task " + a + " is already pushed; cancel it instead\n"; code != 1 || errOut != want {
		t.Errorf("exit %d, stderr %q, want %q", code, errOut, want)
	}
}
