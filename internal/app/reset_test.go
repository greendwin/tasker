package app_test

import (
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// closedTree is a done story over a done child over a cancelled grandchild.
func closedTree(t *testing.T, a *app.App) (story, child, grand string) {
	t.Helper()
	story = mustCreate(t, a, "S", "")
	child = mustCreate(t, a, "C", story)
	grand = mustCreate(t, a, "G", child)
	mustSet(t, a, grand, task.StatusCancelled, false)
	mustSet(t, a, child, task.StatusDone, false)
	mustSet(t, a, story, task.StatusDone, false)
	if got := a.Board().Tasks[story].Status; got != task.StatusDone {
		t.Fatalf("story is %v, want done", got)
	}
	return story, child, grand
}

func mustSet(t *testing.T, a *app.App, id string, s task.Status, force bool) {
	t.Helper()
	if _, err := a.SetStatuses([]string{id}, s, force); err != nil {
		t.Fatalf("SetStatus(%v): %v", s, err)
	}
}

func wantStatuses(t *testing.T, b *task.Board, want task.Status, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if got := b.Tasks[id].Status; got != want {
			t.Errorf("%s (%s) is %v, want %v", b.Tasks[id].Title, id[:7], got, want)
		}
	}
}

// p7: reset --force resets the whole subtree, the named task first.
func TestResetForceResetsTheSubtree(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		story, child, grand := closedTree(t, a)
		got, err := a.SetStatuses([]string{story}, task.StatusPending, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 3 || got[0].ID != story {
			t.Errorf("changed %d tasks, first %v; want 3 with the story first", len(got), got)
		}
		wantStatuses(t, a.Board(), task.StatusPending, story, child, grand)
	})
}

// Review Focus 5: the named task is pending already, its subtasks are not.
func TestResetForceOnAPendingTaskStillResetsItsSubtasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		story, child, grand := closedTree(t, a)
		mustSet(t, a, story, task.StatusPending, false)
		if err := a.CheckStatuses([]string{story}, task.StatusPending, true); err != nil {
			t.Fatal(err)
		}
		got, err := a.SetStatuses([]string{story}, task.StatusPending, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 {
			t.Errorf("changed %d tasks, want 2", len(got))
		}
		wantStatuses(t, a.Board(), task.StatusPending, story, child, grand)
	})
}

func TestResetWithoutForceLeavesSubtasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		story, child, grand := closedTree(t, a)
		if err := a.CheckStatuses([]string{story}, task.StatusPending, false); err != nil {
			t.Fatal(err)
		}
		mustSet(t, a, story, task.StatusPending, false)
		wantStatuses(t, a.Board(), task.StatusPending, story)
		wantStatuses(t, a.Board(), task.StatusDone, child)
		wantStatuses(t, a.Board(), task.StatusCancelled, grand)
	})
}
