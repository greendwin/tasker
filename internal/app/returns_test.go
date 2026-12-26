package app_test

import (
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// Rework under a reviewed parent pulls the parent back to in-progress; these
// tests pin the way back: once nothing beneath it is open, a parent that was
// in review or closed before returns to review, and only to review (k0).

// The rework is finished by a review or a close: the whole chain is in review
// again, written after the work beneath it.
func TestReworkFinishedReturnsTheParentsToReview(t *testing.T) {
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

				got := setStatus(t, dir, first, finish, false)
				if want := []string{first, parent, story}; !slices.Equal(got, want) {
					t.Fatalf("SetStatus changed %v, want %v", got, want)
				}
				b := boardOf(t, dir)
				wantStatuses(t, b, finish, first)
				wantStatuses(t, b, task.StatusInReview, parent, story)
			})
		}
	}
}

// A sibling still open keeps the parents in progress; finishing it too
// returns them.
func TestAnOpenSiblingKeepsTheParentFromReturning(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)
	setStatus(t, dir, story, task.StatusInReview, true)
	setStatuses(t, dir, []string{first, second}, task.StatusInProgress, false)

	if got := setStatus(t, dir, first, task.StatusInReview, false); !slices.Equal(got, []string{first}) {
		t.Fatalf("SetStatus changed %v, want only %s", got, first)
	}
	wantStatuses(t, boardOf(t, dir), task.StatusInProgress, parent, story)

	setStatus(t, dir, second, task.StatusDone, false)
	wantStatuses(t, boardOf(t, dir), task.StatusInReview, parent, story)
}

// Two subtasks finished by one command return each parent once.
func TestFinishingSiblingsTogetherReturnsTheParentsOnce(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)
	setStatus(t, dir, story, task.StatusInReview, true)
	setStatuses(t, dir, []string{first, second}, task.StatusInProgress, false)

	got := setStatuses(t, dir, []string{first, second}, task.StatusDone, false)
	if want := []string{first, second, parent, story}; !slices.Equal(got, want) {
		t.Fatalf("SetStatuses changed %v, want %v", got, want)
	}
}

// A story in progress that was never in review stays there when its parent
// returns.
func TestAStoryNeverReviewedDoesNotReturn(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, _ := seedTree(t, dir)
	setStatuses(t, dir, []string{story, first}, task.StatusInProgress, false)
	setStatus(t, dir, parent, task.StatusInReview, true)
	setStatus(t, dir, first, task.StatusInProgress, false)

	setStatus(t, dir, first, task.StatusInReview, false)

	b := boardOf(t, dir)
	wantStatuses(t, b, task.StatusInReview, first, parent)
	wantStatuses(t, b, task.StatusInProgress, story)
}

// A parent already in review is passed over: closing a reviewed subtask
// returns the story left in progress above it.
func TestReturnPassesAParentAlreadyInReview(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, _ := seedTree(t, dir)
	setStatus(t, dir, story, task.StatusInReview, true)
	setStatus(t, dir, story, task.StatusInProgress, false)
	wantStatuses(t, boardOf(t, dir), task.StatusInReview, parent)

	got := setStatus(t, dir, first, task.StatusDone, false)
	if want := []string{first, story}; !slices.Equal(got, want) {
		t.Fatalf("SetStatus changed %v, want %v", got, want)
	}
	wantStatuses(t, boardOf(t, dir), task.StatusInReview, parent, story)
}

// Lowering a task finishes nothing, so nothing returns through it: a done
// subtask sent to review leaves a restarted parent in progress.
func TestALoweredTaskReturnsNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, parent, first, _ := seedTree(t, dir)
	setStatus(t, dir, parent, task.StatusDone, true)
	setStatus(t, dir, parent, task.StatusInProgress, false)

	if got := setStatus(t, dir, first, task.StatusInReview, false); !slices.Equal(got, []string{first}) {
		t.Fatalf("SetStatus changed %v, want only %s", got, first)
	}
}

// Cancelling a done subtask finishes no work either: a restarted parent stays
// in progress.
func TestTurningDoneIntoCancelledReturnsNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, parent, first, _ := seedTree(t, dir)
	setStatus(t, dir, parent, task.StatusDone, true)
	setStatus(t, dir, parent, task.StatusInProgress, false)

	if got := setStatus(t, dir, first, task.StatusCancelled, false); !slices.Equal(got, []string{first}) {
		t.Fatalf("SetStatus changed %v, want only %s", got, first)
	}
}

// The walk ends at an unreadable parent, as a pull-back's does: the story
// above it stays, and the stub's folder is left byte for byte.
func TestAStubAboveTheWorkStopsTheReturn(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, _ := seedTree(t, dir)
	setStatus(t, dir, story, task.StatusInReview, true)
	setStatus(t, dir, first, task.StatusInProgress, false)
	testrepo.MakeNewer(t, dir, parent)
	before := testrepo.BoardFolder(t, dir, parent)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.SetStatuses([]string{first}, task.StatusInReview, false); err != nil {
			t.Fatalf("SetStatuses: %v", err)
		}
	})
	wantStatuses(t, boardOf(t, dir), task.StatusInProgress, story)
	if testrepo.BoardFolder(t, dir, parent) != before {
		t.Error("the stub's folder changed")
	}
}
