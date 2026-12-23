package app_test

import (
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestReviewAcceptsALeaf(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		s := mustCreate(t, a, "S", "")
		c := mustCreate(t, a, "C", s)
		mustSet(t, a, c, task.StatusInReview, false)
		wantStatuses(t, a.Board(), task.StatusInReview, c)
	})
}

// Review Focus 1: a leaf in review that gains a subtask is healed out of review.
func TestAddingUnderAnInReviewLeafHealsIt(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		l := mustCreate(t, a, "L", "")
		mustSet(t, a, l, task.StatusInReview, false)
		mustCreate(t, a, "X", l)
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		wantStatuses(t, a.Board(), task.StatusInProgress, l)
	})
}
