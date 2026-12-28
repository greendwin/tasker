package app_test

import (
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// Rework under a reviewed or closed parent pulls it back to in-progress; these
// tests pin that finishing the rework leaves it there: the subtasks need not
// be all of the parent's work, so sending it to review is the user's to say
// (e5/1058c12).

func TestReworkFinishedLeavesTheParentsInProgress(t *testing.T) {
	t.Parallel()

	for _, before := range []task.Status{task.StatusInReview, task.StatusDone, task.StatusCancelled} {
		for _, finish := range []task.Status{task.StatusInReview, task.StatusDone, task.StatusCancelled} {
			t.Run(before.String()+" then "+finish.String(), func(t *testing.T) {
				t.Parallel()

				dir := testrepo.New(t)
				story, parent, first, _ := seedTree(t, dir)
				setStatus(t, dir, story, before, true)
				setStatus(t, dir, first, task.StatusInProgress, false)
				wantStatuses(t, boardOf(t, dir), task.StatusInProgress, story, parent, first)

				if got := setStatus(t, dir, first, finish, false); !slices.Equal(got, []string{first}) {
					t.Fatalf("SetStatus changed %v, want only %s", got, first)
				}
				b := boardOf(t, dir)
				wantStatuses(t, b, finish, first)
				wantStatuses(t, b, task.StatusInProgress, parent, story)
			})
		}
	}
}

// The parents go back to review when they are named, with the last rework or
// after it, and need no --force.
func TestReworkedParentsAreReviewedByName(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, _ := seedTree(t, dir)
	setStatus(t, dir, story, task.StatusInReview, true)
	setStatus(t, dir, first, task.StatusInProgress, false)

	setStatuses(t, dir, []string{parent, first}, task.StatusInReview, false)
	b := boardOf(t, dir)
	wantStatuses(t, b, task.StatusInReview, first, parent)
	wantStatuses(t, b, task.StatusInProgress, story)

	setStatus(t, dir, story, task.StatusInReview, false)
	wantStatuses(t, boardOf(t, dir), task.StatusInReview, story)
}
