package app_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// A command that fails part way still reports what it wrote: the board keeps
// the status rule after every write, and the caller can only say what landed
// if it is told.

var errDiskFull = errors.New("tasker: disk full")

// doneChain makes a done story with a done task under it.
func doneChain(t *testing.T, a *app.App) (story, child string) {
	t.Helper()
	story = mustCreate(t, a, "Story", "")
	child = mustCreate(t, a, "Task", story)
	if _, err := a.SetStatuses([]string{story}, task.StatusDone, true); err != nil {
		t.Fatalf("closing the chain: %v", err)
	}
	return story, child
}

func TestPullBackFailingPartWayReportsOnlyWhatLanded(t *testing.T) {
	dir := testrepo.New(t)
	var story, child string
	withApp(t, dir, func(a *app.App) {
		story, child = doneChain(t, a)
		writes := 0
		a.SetWriteForTest(func(id string, to task.Status, next func() error) error {
			writes++
			if writes == 2 {
				return errDiskFull
			}
			return next()
		})

		created, err := a.Create("x", child, "", "")
		if !errors.Is(err, errDiskFull) {
			t.Fatalf("err = %v, want %v", err, errDiskFull)
		}
		if created == nil || created.Task != nil {
			t.Fatalf("created = %+v, want only the pulled ancestors", created)
		}
		if got := idsOf(created.Pulled); !slices.Equal(got, []string{story}) {
			t.Errorf("pulled = %v, want only the story %s", got, story)
		}
	})
	b := boardOf(t, dir)
	wantStatuses(t, b, task.StatusInProgress, story)
	// The child's pull-back failed, so it is still done.
	wantStatuses(t, b, task.StatusDone, child)
	if len(b.Repairs) != 0 {
		t.Errorf("the board breaks the rule: %+v", b.Repairs)
	}
}

func TestMoveFailingAfterThePullBackReportsThePulledParent(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		_, parent := doneChain(t, a)
		loose := mustCreate(t, a, "Loose", "")
		a.SetPlaceForTest(func(id string, next func() error) error {
			if id == loose {
				return errDiskFull
			}
			return next()
		})

		moved, pulled, err := a.Move(loose, parent)
		if !errors.Is(err, errDiskFull) || moved {
			t.Fatalf("moved = %v, err = %v, want false and %v", moved, err, errDiskFull)
		}
		if len(pulled) != 2 || pulled[0].ID != parent || pulled[0].Status != task.StatusInProgress {
			t.Errorf("pulled = %v, want the parent %s then the story, in progress", idsOf(pulled), parent)
		}
	})
}

func TestCreateFailingAfterThePullBackReportsThePulledParent(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		story, child := doneChain(t, a)
		a.SetPlaceForTest(func(id string, next func() error) error {
			if id == "" {
				return errDiskFull
			}
			return next()
		})

		created, err := a.Create("x", child, "", "")
		if !errors.Is(err, errDiskFull) {
			t.Fatalf("err = %v, want %v", err, errDiskFull)
		}
		if created == nil || created.Task != nil {
			t.Fatalf("created = %+v, want only the pulled ancestors", created)
		}
		if got := idsOf(created.Pulled); !slices.Equal(got, []string{child, story}) {
			t.Errorf("pulled = %v, want %v", got, []string{child, story})
		}
	})
}

func TestOrderFailingPartWayReportsWhatLanded(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		story, anchor := doneChain(t, a)
		first := mustCreate(t, a, "First", "")
		second := mustCreate(t, a, "Second", "")
		var placed []string
		a.SetPlaceForTest(func(id string, next func() error) error {
			if len(placed) == 1 {
				return errDiskFull
			}
			placed = append(placed, id)
			return next()
		})

		got, err := a.Order(anchor, []string{first, second})
		if !errors.Is(err, errDiskFull) {
			t.Fatalf("err = %v, want %v", err, errDiskFull)
		}
		ids := idsOf(got)
		if len(placed) != 1 || !slices.Contains(ids, placed[0]) || !slices.Contains(ids, story) {
			t.Errorf("returned %v, want the placed %v and the pulled story %s", ids, placed, story)
		}
	})
}

func TestSetStatusesReloadFailureReturnsTheWrittenTasks(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		first := mustCreate(t, a, "First", "")
		second := mustCreate(t, a, "Second", "")
		a.SetReloadForTest(func(next func() error) error { return errDiskFull })

		got, err := a.SetStatuses([]string{first, second}, task.StatusDone, false)
		if !errors.Is(err, errDiskFull) {
			t.Fatalf("err = %v, want %v", err, errDiskFull)
		}
		if ids := idsOf(got); !slices.Equal(ids, []string{first, second}) {
			t.Fatalf("returned %v, want %v", ids, []string{first, second})
		}
		for _, tk := range got {
			if tk.Status != task.StatusDone {
				t.Errorf("%s returned as %v, want done", tk.ID, tk.Status)
			}
		}
	})
}
