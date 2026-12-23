package app_test

import (
	"io"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// syncApp syncs dir through app.Sync.
func syncApp(t *testing.T, dir string) gitbug.SyncResult {
	t.Helper()
	res, err := app.Sync(dir, gitbug.SyncOptions{Stderr: io.Discard})
	if err != nil {
		t.Fatalf("Sync(%s): %v", dir, err)
	}
	return res
}

// A merge that leaves a done story over open work is healed before it is
// pushed: the remote's board needs no repair.
func TestAppSyncHealsTheMerge(t *testing.T) {
	t.Parallel()

	remote := t.TempDir()
	gitIn(t, remote, "init", "--bare")
	a, b := testrepo.New(t), testrepo.New(t)
	gitIn(t, a, "remote", "add", "origin", remote)
	gitIn(t, b, "remote", "add", "origin", remote)

	var story, child string
	withApp(t, a, func(x *app.App) {
		story = mustCreate(t, x, "Story", "")
		child = mustCreate(t, x, "Child", story)
	})
	syncApp(t, a)
	syncApp(t, b)

	withApp(t, a, func(x *app.App) {
		if _, err := x.SetStatuses([]string{story, child}, task.StatusDone, false); err != nil {
			t.Fatalf("closing the story: %v", err)
		}
	})
	syncApp(t, a)
	var fresh string
	withApp(t, b, func(x *app.App) {
		fresh = mustCreate(t, x, "Fresh", story)
	})

	syncApp(t, b)
	syncApp(t, a)
	board := boardOf(t, a)
	if len(board.Repairs) != 0 {
		t.Errorf("repairs on the synced board: %+v", board.Repairs)
	}
	if board.Tasks[fresh] == nil {
		t.Fatalf("A lacks %s", fresh)
	}
	if got := board.Tasks[story].Status; got == task.StatusDone {
		t.Errorf("story is %v, want it reopened over its open child", got)
	}
}
