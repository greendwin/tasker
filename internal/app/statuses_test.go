package app_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// The status rule: a task is never further along than the work beneath it,
// and nothing moves a parent ahead unless it is named. These tests pin the
// set planner every status command goes through.

// A refusal over work still beneath a task says "open" for a review, where
// only open work blocks, and "unfinished" for a close.
func TestNeedsForceErrorWording(t *testing.T) {
	t.Parallel()

	tk := &task.Task{ID: "abc1234"}
	open := []*task.Task{{ID: "d1"}, {ID: "d2"}}
	for to, want := range map[task.Status]string{
		task.StatusInReview:  "tasker: task abc1234 has 2 open subtasks; use --force",
		task.StatusDone:      "tasker: task abc1234 has 2 unfinished subtasks; use --force",
		task.StatusCancelled: "tasker: task abc1234 has 2 unfinished subtasks; use --force",
	} {
		err := &app.NeedsForceError{Task: tk, Open: open, To: to}
		if got := err.Error(); got != want {
			t.Errorf("To %v: Error() = %q, want %q", to, got, want)
		}
	}
}

// Finishing the last open subtask is a statement about that subtask only: the
// parents above it stay where they are until someone names them.
func TestFinishingTheLastSubtaskLeavesTheParentsOpen(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)

	setStatuses(t, dir, []string{first}, task.StatusDone, false)
	if got := setStatuses(t, dir, []string{second}, task.StatusDone, false); !slices.Equal(got, []string{second}) {
		t.Fatalf("finishing the last subtask changed %v, want only %s", got, second)
	}
	wantStatuses(t, boardOf(t, dir), task.StatusPending, parent, story)
}

// A parent and its children named in one command are judged against the end
// state of the whole command, so the order they are given in does not matter.
func TestParentAndChildInEitherOrder(t *testing.T) {
	t.Parallel()

	orders := [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	for _, order := range orders {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			dir := testrepo.New(t)
			story, parent, first, second := seedTree(t, dir)
			ids := []string{parent, first, second}
			var refs []string
			for _, i := range order {
				refs = append(refs, ids[i])
			}

			setStatuses(t, dir, refs, task.StatusDone, false)

			b := boardOf(t, dir)
			wantStatuses(t, b, task.StatusDone, first, second, parent)
			wantStatuses(t, b, task.StatusPending, story)
		})
	}
}

// Review on a parent follows the same rule as done: open work beneath it is
// refused unless it is named too or carried by --force, and work already past
// review is left where it is.
func TestReviewOnAParent(t *testing.T) {
	t.Parallel()

	t.Run("refused over open subtasks", func(t *testing.T) {
		dir := testrepo.New(t)
		story, parent, first, second := seedTree(t, dir)
		withApp(t, dir, func(a *app.App) {
			for name, call := range map[string]func() error{
				"CheckStatuses": func() error { return a.CheckStatuses([]string{parent}, task.StatusInReview, false) },
				"SetStatuses": func() error {
					_, err := a.SetStatuses([]string{parent}, task.StatusInReview, false)
					return err
				},
			} {
				err := call()
				var needsForce *app.NeedsForceError
				if !errors.As(err, &needsForce) {
					t.Fatalf("%s err = %v, want a *NeedsForceError", name, err)
				}
				if needsForce.Task.ID != parent {
					t.Errorf("%s refusal names %s, want %s", name, needsForce.Task.ID, parent)
				}
				if want := []string{first, second}; !slices.Equal(idsOf(needsForce.Open), want) {
					t.Errorf("%s open = %v, want %v", name, idsOf(needsForce.Open), want)
				}
			}
		})
		wantStatuses(t, boardOf(t, dir), task.StatusPending, story, parent, first, second)
	})

	t.Run("named with its subtasks", func(t *testing.T) {
		dir := testrepo.New(t)
		story, parent, first, second := seedTree(t, dir)
		setStatuses(t, dir, []string{parent, first, second}, task.StatusInReview, false)
		b := boardOf(t, dir)
		wantStatuses(t, b, task.StatusInReview, parent, first, second)
		wantStatuses(t, b, task.StatusPending, story)
	})

	t.Run("forced over a done subtask", func(t *testing.T) {
		dir := testrepo.New(t)
		_, parent, first, second := seedTree(t, dir)
		setStatuses(t, dir, []string{first}, task.StatusDone, false)
		setStatuses(t, dir, []string{parent}, task.StatusInReview, true)
		b := boardOf(t, dir)
		wantStatuses(t, b, task.StatusInReview, parent, second)
		wantStatuses(t, b, task.StatusDone, first)
	})
}

// done --rev hands the app every task in review; a story reviewed with its
// work closes with it in one command, no force needed.
func TestDoneRevClosesAReviewedStory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)
	setStatuses(t, dir, []string{story}, task.StatusInReview, true)
	wantStatuses(t, boardOf(t, dir), task.StatusInReview, story, parent, first, second)

	setStatuses(t, dir, []string{story, parent, first, second}, task.StatusDone, false)
	wantStatuses(t, boardOf(t, dir), task.StatusDone, story, parent, first, second)
}

// Work in review is not finished work: closing over it is asked for twice.
func TestDoneOverWorkInReviewNeedsForce(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, parent, first, second := seedTree(t, dir)
	setStatuses(t, dir, []string{first, second}, task.StatusInReview, false)

	withApp(t, dir, func(a *app.App) {
		_, err := a.SetStatuses([]string{parent}, task.StatusDone, false)
		var needsForce *app.NeedsForceError
		if !errors.As(err, &needsForce) {
			t.Fatalf("SetStatuses err = %v, want a *NeedsForceError", err)
		}
		if want := []string{first, second}; !slices.Equal(idsOf(needsForce.Open), want) {
			t.Errorf("open = %v, want %v", idsOf(needsForce.Open), want)
		}
	})
	b := boardOf(t, dir)
	wantStatuses(t, b, task.StatusPending, parent)
	wantStatuses(t, b, task.StatusInReview, first, second)
}

// A forced reset of a closed wide tree drops each parent before the work
// beneath it, so every prefix of its writes keeps the status rule.
func TestForcedResetOfAWideTreeWritesParentsFirst(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var story string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Story", "")
		for i := range 3 {
			child := mustCreate(t, a, fmt.Sprintf("Child %d", i), story)
			mustCreate(t, a, fmt.Sprintf("Grand %d.a", i), child)
			mustCreate(t, a, fmt.Sprintf("Grand %d.b", i), child)
		}
		if _, err := a.SetStatuses([]string{story}, task.StatusDone, true); err != nil {
			t.Fatalf("closing the tree: %v", err)
		}
	})

	b := boardOf(t, dir)
	status := make(map[string]task.Status, len(b.Tasks))
	for id, tk := range b.Tasks {
		status[id] = tk.Status
	}
	var writes int
	withApp(t, dir, func(a *app.App) {
		a.SetWriteForTest(func(id string, to task.Status, next func() error) error {
			status[id] = to
			writes++
			for pid, p := range b.Tasks {
				for _, c := range b.Children[pid] {
					if status[p.ID].Rank() > status[c.ID].Rank() {
						t.Fatalf("after write %d (%s), %s is %v over %s at %v", writes, id, pid, status[pid], c.ID, status[c.ID])
					}
				}
			}
			return next()
		})
		if _, err := a.SetStatuses([]string{story}, task.StatusPending, true); err != nil {
			t.Fatalf("reset: %v", err)
		}
	})
	if writes != 10 {
		t.Errorf("writes = %d, want 10", writes)
	}
}

// A task falling behind pulls back each ancestor ahead of it to its own rank
// (in review over review, in progress over open work), and stops at the first
// ancestor that is not ahead.
func TestLoweringAChildPullsBackOnlyAsFarAsNeeded(t *testing.T) {
	t.Parallel()

	t.Run("review under done", func(t *testing.T) {
		dir := testrepo.New(t)
		story, parent, first, second := seedTree(t, dir)
		setStatuses(t, dir, []string{story}, task.StatusDone, true)

		got := setStatuses(t, dir, []string{first}, task.StatusInReview, false)
		if want := []string{story, parent, first}; !slices.Equal(got, want) {
			t.Errorf("changed %v, want %v", got, want)
		}
		b := boardOf(t, dir)
		wantStatuses(t, b, task.StatusInReview, story, parent, first)
		wantStatuses(t, b, task.StatusDone, second)
	})

	t.Run("start under done", func(t *testing.T) {
		dir := testrepo.New(t)
		story, parent, first, second := seedTree(t, dir)
		setStatuses(t, dir, []string{story}, task.StatusDone, true)

		setStatuses(t, dir, []string{first}, task.StatusInProgress, false)
		b := boardOf(t, dir)
		wantStatuses(t, b, task.StatusInProgress, story, parent, first)
		wantStatuses(t, b, task.StatusDone, second)
	})

	t.Run("stops at an open ancestor", func(t *testing.T) {
		dir := testrepo.New(t)
		story, parent, first, _ := seedTree(t, dir)
		setStatuses(t, dir, []string{parent}, task.StatusDone, true)
		setStatuses(t, dir, []string{story}, task.StatusInProgress, false)

		got := setStatuses(t, dir, []string{first}, task.StatusInProgress, false)
		if want := []string{parent, first}; !slices.Equal(got, want) {
			t.Errorf("changed %v, want %v: the in-progress story is not written", got, want)
		}
		wantStatuses(t, boardOf(t, dir), task.StatusInProgress, story, parent, first)
	})

	t.Run("start under cancelled", func(t *testing.T) {
		dir := testrepo.New(t)
		story, parent, first, second := seedTree(t, dir)
		setStatuses(t, dir, []string{story}, task.StatusCancelled, true)

		setStatuses(t, dir, []string{first}, task.StatusInProgress, false)
		b := boardOf(t, dir)
		wantStatuses(t, b, task.StatusInProgress, story, parent, first)
		wantStatuses(t, b, task.StatusCancelled, second)
	})
}

// The spec's example: review --force on a pending story and a done subtask.
// The subtask is lowered to review, which pulls its done parent back to review
// under the story's new review status; the done sibling is left alone.
func TestReviewForceUnderAPendingStoryPullsTheDoneTaskToReview(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)
	setStatuses(t, dir, []string{parent}, task.StatusDone, true)

	setStatuses(t, dir, []string{story, first}, task.StatusInReview, true)
	b := boardOf(t, dir)
	wantStatuses(t, b, task.StatusInReview, story, parent, first)
	wantStatuses(t, b, task.StatusDone, second)
}

// An ancestor that is both named and in the pull-back chain of another named
// task is one write, not two; and moves back go shallowest first.
func TestANamedAncestorIsWrittenOnce(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, _ := seedTree(t, dir)
	setStatuses(t, dir, []string{story}, task.StatusDone, true)

	got := setStatuses(t, dir, []string{first, story}, task.StatusInProgress, false)
	if want := []string{story, parent, first}; !slices.Equal(got, want) {
		t.Errorf("changed %v, want %v", got, want)
	}
	wantStatuses(t, boardOf(t, dir), task.StatusInProgress, story, parent, first)
}

// Moves ahead go deepest first, siblings in tree order, so the work beneath a
// task is always closed before the task itself.
func TestForwardWritesGoDeepestFirst(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)

	got := setStatuses(t, dir, []string{story}, task.StatusDone, true)
	if want := []string{first, second, parent, story}; !slices.Equal(got, want) {
		t.Errorf("changed %v, want %v", got, want)
	}
}

// Writing is not atomic, but the order is chosen so that every state in
// between satisfies the rule: a failure part way leaves a board heal has
// nothing to say about, and the tasks written so far are reported.
func TestAFailedWriteLeavesTheRuleIntact(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		seed  func(t *testing.T, dir, story string)
		refs  func(story, first string) []string
		to    task.Status
		force bool
	}{
		{
			name:  "done --force story",
			seed:  func(t *testing.T, dir, story string) {},
			refs:  func(story, first string) []string { return []string{story} },
			to:    task.StatusDone,
			force: true,
		},
		{
			name: "start first under done",
			seed: func(t *testing.T, dir, story string) {
				setStatuses(t, dir, []string{story}, task.StatusDone, true)
			},
			refs: func(story, first string) []string { return []string{first} },
			to:   task.StatusInProgress,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := testrepo.New(t)
			story, _, first, _ := seedTree(t, dir)
			c.seed(t, dir, story)

			var attempted []string
			boom := errors.New("boom")
			withApp(t, dir, func(a *app.App) {
				a.SetWriteForTest(func(id string, to task.Status, next func() error) error {
					attempted = append(attempted, id)
					if len(attempted) == 3 {
						return boom
					}
					return next()
				})
				written, err := a.SetStatuses(c.refs(story, first), c.to, c.force)
				if !errors.Is(err, boom) {
					t.Fatalf("SetStatuses err = %v, want the failed write", err)
				}
				if want := attempted[:2]; !slices.Equal(idsOf(written), want) {
					t.Errorf("returned %v, want the two tasks written, %v", idsOf(written), want)
				}
			})

			// The board heals in memory as it loads, so a rank walk alone
			// would always pass; no heal repair is the real evidence that
			// the stored statuses obey the rule.
			b := boardOf(t, dir)
			for _, r := range b.Repairs {
				t.Errorf("the partial write left a heal repair: %s", r.Message)
			}
			for id, tk := range b.Tasks {
				for _, ch := range b.Children[id] {
					if tk.Status.Rank() > ch.Status.Rank() {
						t.Errorf("%s (%v) is ahead of its child %s (%v)", id, tk.Status, ch.ID, ch.Status)
					}
				}
			}
		})
	}
}

// Duplicate references count once, and a command with nothing to change
// writes and returns nothing.
func TestSetStatusesDeduplicatesAndSkipsNoOps(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, _, first, _ := seedTree(t, dir)

	if got := setStatuses(t, dir, []string{first, first}, task.StatusInProgress, false); !slices.Equal(got, []string{first}) {
		t.Errorf("changed %v, want %s once", got, first)
	}
	if got := testrepo.WriteCount(t, dir, first); got != 2 {
		t.Errorf("the task took %d commits, want 2: the creation and one start", got)
	}
	withApp(t, dir, func(a *app.App) {
		changed, err := a.SetStatuses([]string{first}, task.StatusInProgress, false)
		if changed != nil || err != nil {
			t.Errorf("SetStatuses = %v, %v; want nil, nil", changed, err)
		}
	})
}

// setStatuses applies one status command in its own session and returns the
// ids of the tasks it wrote, in write order.
func setStatuses(t *testing.T, dir string, refs []string, s task.Status, force bool) []string {
	t.Helper()

	var out []string
	withApp(t, dir, func(a *app.App) {
		changed, err := a.SetStatuses(refs, s, force)
		if err != nil {
			t.Fatalf("SetStatuses(%v, %v, force=%v): %v", refs, s, force, err)
		}
		out = idsOf(changed)
	})
	return out
}

// A forced close for a user who was shown the subtasks closes those and no
// other: with one more, nothing is written.
func TestSetStatusesOverCarriesOnlyWhatWasShown(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		story := mustCreate(t, a, "Story", "")
		first := mustCreate(t, a, "First", story)
		late := mustCreate(t, a, "Late", story)

		written, err := a.SetStatusesOver([]string{story}, task.StatusDone, []string{first})
		if !errors.Is(err, task.ErrMoreSubtasks) || len(written) != 0 {
			t.Errorf("with one not shown: wrote %d, %v, want ErrMoreSubtasks", len(written), err)
		}
		for _, id := range []string{story, first, late} {
			if got := a.Board().Tasks[id].Status; got != task.StatusPending {
				t.Errorf("%s is %v, want pending", id, got)
			}
		}

		if written, err = a.SetStatusesOver([]string{story}, task.StatusDone, []string{first, late}); err != nil || len(written) != 3 {
			t.Errorf("with all shown: wrote %d, %v, want 3", len(written), err)
		}
	})
}
