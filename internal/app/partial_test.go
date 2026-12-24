package app_test

import (
	"errors"
	"slices"
	"strings"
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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		first := mustCreate(t, a, "First", "")
		second := mustCreate(t, a, "Second", "")
		a.SetReloadForTest(func(next func() error) error { return errDiskFull })

		got, err := a.SetStatuses([]string{first, second}, task.StatusDone, false)
		if !errors.Is(err, errDiskFull) || !errors.Is(err, app.ErrReadBack) {
			t.Fatalf("err = %v, want %v and ErrReadBack", err, errDiskFull)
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

func failReadBack(a *app.App) {
	a.SetReloadForTest(func(func() error) error { return errDiskFull })
}

func wantReadBack(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, app.ErrReadBack) || !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want ErrReadBack wrapping %v", err, errDiskFull)
	}
}

func TestMoveReadBackFailureReportsTheMove(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		first := mustCreate(t, a, "First", "")
		second := mustCreate(t, a, "Second", "")
		failReadBack(a)

		moved, _, err := a.Move(second, first)
		wantReadBack(t, err)
		if !moved {
			t.Fatal("moved = false, want true: the labels were written")
		}
	})
}

func TestMovePullBackReadBackFailureReportsCopies(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		parent := mustCreate(t, a, "Parent", "")
		other := mustCreate(t, a, "Other", "")
		if _, err := a.SetStatuses([]string{parent}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
		failReadBack(a)

		moved, pulled, err := a.Move(other, parent)
		wantReadBack(t, err)
		if moved {
			t.Fatal("moved = true, want false: the move itself was not written")
		}
		if len(pulled) != 1 || pulled[0].ID != parent || pulled[0].Status != task.StatusInProgress {
			t.Fatalf("pulled = %v, want the parent in progress", pulled)
		}
	})
}

func TestMoveToCategoryReadBackFailureReportsTheMove(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		parent := mustCreate(t, a, "Parent", "")
		child := mustCreate(t, a, "Child", parent)
		failReadBack(a)

		moved, err := a.MoveToCategory(child, "")
		wantReadBack(t, err)
		if !moved {
			t.Fatal("moved = false, want true")
		}
	})
}

func TestCreateReadBackFailureReturnsACopy(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		failReadBack(a)

		c, err := a.Create("New", "", "", "")
		wantReadBack(t, err)
		if c == nil || c.Task == nil {
			t.Fatalf("Creation = %+v, want a task", c)
		}
		if c.Task.Title != "New" || c.Task.ID == "" || c.Task.Status != task.StatusPending {
			t.Fatalf("task = %+v", c.Task)
		}
		if c.ReclaimedFrom != nil {
			t.Fatalf("ReclaimedFrom = %v, want nil", c.ReclaimedFrom)
		}
	})
}

// A read-back that succeeds but does not show the new task is a failed
// read-back all the same: the task was written, so it is reported as written,
// and the caller does not write it again.
func TestCreateMissingFromTheReadBackReturnsACopy(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		// The reload is skipped: the board read back is the one from before
		// the write.
		a.SetReloadForTest(func(func() error) error { return nil })

		c, err := a.Create("New", "", "", "")
		if !errors.Is(err, app.ErrReadBack) {
			t.Fatalf("err = %v, want ErrReadBack", err)
		}
		if c == nil || c.Task == nil || c.Task.Title != "New" || c.Task.ID == "" {
			t.Fatalf("Creation = %+v, want the task as written", c)
		}
		if !strings.Contains(err.Error(), "is not in the repository it was written to") {
			t.Errorf("err = %v, want it to say the task is missing", err)
		}
	})
}

func TestOrderReadBackFailureReturnsCopies(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		first := mustCreate(t, a, "First", "")
		mustCreate(t, a, "Second", "")
		third := mustCreate(t, a, "Third", "")
		failReadBack(a)

		got, err := a.Order(first, []string{third})
		wantReadBack(t, err)
		if !slices.Equal(idsOf(got), []string{third}) {
			t.Fatalf("returned %v, want %v", idsOf(got), []string{third})
		}
	})
}

var errUnreadable = errors.New("tasker: board unreadable")

// wantBoth is a write failure and a failed read-back together: both stay in
// the error, so the caller still knows the board it holds is stale.
func wantBoth(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, errDiskFull) || !errors.Is(err, app.ErrReadBack) || !errors.Is(err, errUnreadable) {
		t.Fatalf("err = %v, want %v joined with ErrReadBack wrapping %v", err, errDiskFull, errUnreadable)
	}
}

func TestWriteAndReadBackFailingTogetherKeepBothErrors(t *testing.T) {
	t.Parallel()

	failReload := func(a *app.App) {
		a.SetReloadForTest(func(func() error) error { return errUnreadable })
	}

	t.Run("status", func(t *testing.T) {
		withApp(t, testrepo.New(t), func(a *app.App) {
			x := mustCreate(t, a, "X", "")
			y := mustCreate(t, a, "Y", "")
			a.SetWriteForTest(func(id string, to task.Status, next func() error) error {
				if id == y {
					return errDiskFull
				}
				return next()
			})
			failReload(a)

			got, err := a.SetStatuses([]string{x, y}, task.StatusDone, false)
			wantBoth(t, err)
			if !slices.Equal(idsOf(got), []string{x}) {
				t.Errorf("returned %v, want only %s", idsOf(got), x)
			}
		})
	})

	t.Run("pull-back", func(t *testing.T) {
		withApp(t, testrepo.New(t), func(a *app.App) {
			story, child := doneChain(t, a)
			writes := 0
			a.SetWriteForTest(func(id string, to task.Status, next func() error) error {
				writes++
				if writes == 2 {
					return errDiskFull
				}
				return next()
			})
			failReload(a)

			created, err := a.Create("x", child, "", "")
			wantBoth(t, err)
			if created == nil || !slices.Equal(idsOf(created.Pulled), []string{story}) {
				t.Errorf("created = %+v, want the pulled story %s", created, story)
			}
		})
	})

	t.Run("order", func(t *testing.T) {
		withApp(t, testrepo.New(t), func(a *app.App) {
			anchor := mustCreate(t, a, "Anchor", "")
			first := mustCreate(t, a, "First", "")
			second := mustCreate(t, a, "Second", "")
			placed := 0
			a.SetPlaceForTest(func(id string, next func() error) error {
				placed++
				if placed == 2 {
					return errDiskFull
				}
				return next()
			})
			failReload(a)

			got, err := a.Order(anchor, []string{second, first})
			wantBoth(t, err)
			if len(got) != 1 {
				t.Errorf("returned %v, want the one placed task", idsOf(got))
			}
		})
	})
}

func TestReadBackErrorNamesTheCauseWithoutASecondPrefix(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		x := mustCreate(t, a, "X", "")
		failReadBack(a)

		_, err := a.SetStatuses([]string{x}, task.StatusDone, false)
		wantReadBack(t, err)
		want := "tasker: written, but the board could not be read back: disk full"
		if err.Error() != want {
			t.Fatalf("err = %q, want %q", err.Error(), want)
		}
	})
}

// failReadBackAfter lets the first n read-backs through and fails the rest:
// with n = 1 the pull-back's succeeds and the final one fails.
func failReadBackAfter(a *app.App, n int) {
	calls := 0
	a.SetReloadForTest(func(next func() error) error {
		calls++
		if calls <= n {
			return next()
		}
		return errDiskFull
	})
}

func TestMoveFinalReadBackFailureAfterAGoodPullBack(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		story, _ := doneChain(t, a)
		open := mustCreate(t, a, "Open", "")
		failReadBackAfter(a, 1)

		moved, pulled, err := a.Move(open, story)
		wantReadBack(t, err)
		if !moved {
			t.Error("moved = false, want true: the move's labels were written")
		}
		if len(pulled) != 1 || pulled[0].ID != story {
			t.Errorf("pulled = %v, want the story", idsOf(pulled))
		}
	})
}

func TestCreateUnderADoneParentWithAFailedReadBack(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		story, _ := doneChain(t, a)
		failReadBackAfter(a, 1)

		c, err := a.Create("New", story, "", "")
		wantReadBack(t, err)
		if c == nil || c.Task == nil || c.Task.ParentID != story {
			t.Fatalf("Creation = %+v, want the task under %s", c, story)
		}
		if got := idsOf(c.Pulled); !slices.Equal(got, []string{story}) {
			t.Errorf("Pulled = %v, want [%s]", got, story)
		}
	})
}

func TestCreateReadBackCopyCarriesItsCategoryAndOrder(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		cat, err := a.NewCategory("Work")
		if err != nil {
			t.Fatal(err)
		}
		failReadBack(a)

		c, err := a.Create("New", "", "", "Work")
		wantReadBack(t, err)
		if c.Task.Cat != cat.ID || c.Task.CatID != cat.ID {
			t.Errorf("Cat, CatID = %q, %q, want %s", c.Task.Cat, c.Task.CatID, cat.ID)
		}
		if c.Task.Ord == "" {
			t.Error("Ord is empty, want the key the task was written with")
		}
	})
}

func TestOrderReadBackCopyOfAReparentedTask(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		cat, err := a.NewCategory("Work")
		if err != nil {
			t.Fatal(err)
		}
		anchor := mustCreate(t, a, "Anchor", "")
		if _, err := a.MoveToCategory(anchor, "Work"); err != nil {
			t.Fatal(err)
		}
		story := mustCreate(t, a, "Story", "")
		child := mustCreate(t, a, "Child", story)
		before := a.Board().Tasks[child]
		failReadBack(a)

		got, err := a.Order(anchor, []string{child})
		wantReadBack(t, err)
		if len(got) != 1 || got[0].ID != child {
			t.Fatalf("returned %v, want only %s", idsOf(got), child)
		}
		c := got[0]
		if c.ParentID != "" {
			t.Errorf("ParentID = %q, want the root", c.ParentID)
		}
		if c.Cat != cat.ID || c.CatID != cat.ID {
			t.Errorf("Cat, CatID = %q, %q, want the anchor's category %s", c.Cat, c.CatID, cat.ID)
		}
		if c.Ord == "" || c.Ord == before.Ord {
			t.Errorf("Ord = %q, want the key it was placed with, not %q", c.Ord, before.Ord)
		}
	})
}
