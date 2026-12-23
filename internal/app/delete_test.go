package app_test

import (
	"errors"
	"io"
	"os/exec"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// n0: deleting the last open child leaves the parent as it is.
func TestDeleteLeafLeavesTheParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var story, open string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "S", "")
		done := mustCreate(t, a, "Done", story)
		open = mustCreate(t, a, "Open", story)
		mustSet(t, a, done, task.StatusDone, false)

		removed, err := a.Delete(open, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(removed) != 1 || removed[0].ID != open {
			t.Errorf("removed %v, want the open child", removed)
		}
	})
	b := boardOf(t, dir)
	if b.Tasks[open] != nil {
		t.Error("the task is still on the board")
	}
	if got := b.Tasks[story].Status; got != task.StatusPending {
		t.Errorf("story is %v, want pending", got)
	}
}

func TestDeleteWithSubtasksNeedsForce(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		story := mustCreate(t, a, "S", "")
		child := mustCreate(t, a, "C", story)
		mustSet(t, a, child, task.StatusDone, false)

		if err := a.CheckDelete(story, false); !errors.Is(err, app.ErrNeedsForce) {
			t.Errorf("CheckDelete = %v, want ErrNeedsForce", err)
		}
		if _, err := a.Delete(story, false); !errors.Is(err, app.ErrNeedsForce) {
			t.Errorf("Delete = %v, want ErrNeedsForce", err)
		}
		if len(a.Board().Tasks) != 2 {
			t.Errorf("board holds %d tasks, want 2", len(a.Board().Tasks))
		}
	})
}

func TestDeleteForceRemovesTheSubtree(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var keep string
	withApp(t, dir, func(a *app.App) {
		keep = mustCreate(t, a, "Keep", "")
		story := mustCreate(t, a, "S", "")
		child := mustCreate(t, a, "C", story)
		mustCreate(t, a, "G", child)

		removed, err := a.Delete(story, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(removed) != 3 {
			t.Errorf("removed %d tasks, want 3", len(removed))
		}
	})
	b := boardOf(t, dir)
	if len(b.Tasks) != 1 || b.Tasks[keep] == nil {
		t.Errorf("board = %v, want only Keep", b.Tasks)
	}
}

func TestDeletePushedIsRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitIn(t, dir, "remote", "add", "origin", t.TempDir())
	var story string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "S", "")
	})
	gitIn(t, dir, "update-ref", "refs/tasker/remotes/origin/data", "refs/tasker/data")

	withApp(t, dir, func(a *app.App) {
		err := a.CheckDelete(story, false)
		if !errors.Is(err, app.ErrPushed) {
			t.Fatalf("CheckDelete = %v, want ErrPushed", err)
		}
		alias := a.Board().Tasks[story].Alias
		if want := "tasker: task " + alias + " is already pushed; cancel it instead"; err.Error() != want {
			t.Errorf("message = %q, want %q", err.Error(), want)
		}
		if _, err := a.Delete(story, true); !errors.Is(err, app.ErrPushed) {
			t.Errorf("Delete = %v, want ErrPushed", err)
		}
	})
	if boardOf(t, dir).Tasks[story] == nil {
		t.Error("the pushed task was removed")
	}
}

func TestMoveDeleteRefusedAfterSync(t *testing.T) {
	t.Parallel()

	remote := t.TempDir()
	gitIn(t, remote, "init", "--bare")
	dir := testrepo.New(t)
	gitIn(t, dir, "remote", "add", "origin", remote)
	var story string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "S", "")
		if err := a.CheckDelete(story, false); err != nil {
			t.Fatalf("CheckDelete before sync = %v, want nil", err)
		}
	})

	if _, err := gitbug.Sync(dir, gitbug.SyncOptions{Stderr: io.Discard}); err != nil {
		t.Fatal(err)
	}

	withApp(t, dir, func(a *app.App) {
		if err := a.CheckDelete(story, false); !errors.Is(err, app.ErrPushed) {
			t.Fatalf("CheckDelete after sync = %v, want ErrPushed", err)
		}
		fresh := mustCreate(t, a, "Fresh", "")
		if err := a.CheckDelete(fresh, false); err != nil {
			t.Fatalf("CheckDelete of a task made after sync = %v, want nil", err)
		}
	})
}
