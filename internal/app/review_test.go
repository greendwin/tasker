package app_test

import (
	"errors"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// p4: only a task without subtasks goes to review.
func TestReviewRefusesATaskWithSubtasks(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		s := mustCreate(t, a, "S", "")
		c := mustCreate(t, a, "C", s)
		for _, force := range []bool{false, true} {
			var rp *app.ReviewParentError
			if err := a.CheckStatus(s, task.StatusInReview, force); !errors.As(err, &rp) {
				t.Errorf("CheckStatus(force=%t) = %v, want ReviewParentError", force, err)
			}
			if _, err := a.SetStatus(s, task.StatusInReview, force); !errors.As(err, &rp) {
				t.Errorf("SetStatus(force=%t) = %v, want ReviewParentError", force, err)
			}
		}
		wantStatuses(t, a.Board(), task.StatusPending, s)

		// A closed subtask still makes it a parent.
		mustSet(t, a, c, task.StatusCancelled, false)
		mustSet(t, a, s, task.StatusPending, false)
		if _, err := a.SetStatus(s, task.StatusInReview, false); err == nil {
			t.Error("a parent over a cancelled subtask went to review")
		}
	})
}

func TestReviewAcceptsALeaf(t *testing.T) {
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
