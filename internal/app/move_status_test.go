package app_test

import (
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// The status rule for a move: work arriving under a task that is ahead of it
// pulls that task, and the chain above it, back to what the work is. Leaving
// a parent changes nothing about it: nothing here closes a parent.

func mustMove(t *testing.T, dir, ref, parentRef string) {
	t.Helper()
	withApp(t, dir, func(a *app.App) {
		if _, _, err := a.Move(ref, parentRef); err != nil {
			t.Fatalf("Move(%s, %q): %v", ref, parentRef, err)
		}
	})
}

func wantStatus(t *testing.T, b *task.Board, what, id string, want task.Status) {
	t.Helper()
	if got := b.Tasks[id].Status; got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func TestMoveOpenTaskUnderClosedParentReopensChain(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var s1, d, x string
	withApp(t, dir, func(a *app.App) {
		s1 = mustCreate(t, a, "Build authentication", "")
		d = mustCreate(t, a, "Implement JWT tokens", s1)
		s2 := mustCreate(t, a, "Ship the installer", "")
		mustCreate(t, a, "Write the docs", s2)
		x = mustCreate(t, a, "Key rotation", s2)
	})
	setStatus(t, dir, s1, task.StatusDone, true)

	mustMove(t, dir, x, d)

	b := boardOf(t, dir)
	wantStatus(t, b, "new parent", d, task.StatusInProgress)
	wantStatus(t, b, "story above it", s1, task.StatusInProgress)
	wantStatus(t, b, "moved task", x, task.StatusPending)
}

func TestMoveClosedTaskUnderClosedParentChangesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var s1, d, x string
	withApp(t, dir, func(a *app.App) {
		s1 = mustCreate(t, a, "Build authentication", "")
		d = mustCreate(t, a, "Implement JWT tokens", s1)
		s2 := mustCreate(t, a, "Ship the installer", "")
		mustCreate(t, a, "Write the docs", s2)
		x = mustCreate(t, a, "Key rotation", s2)
	})
	setStatus(t, dir, s1, task.StatusDone, true)
	setStatus(t, dir, x, task.StatusDone, false)

	mustMove(t, dir, x, d)

	b := boardOf(t, dir)
	wantStatus(t, b, "new parent", d, task.StatusDone)
	wantStatus(t, b, "story above it", s1, task.StatusDone)
}

func TestMoveClosedTaskUnderOpenLeafChangesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var leaf, x string
	withApp(t, dir, func(a *app.App) {
		leaf = mustCreate(t, a, "Build authentication", "")
		s2 := mustCreate(t, a, "Ship the installer", "")
		mustCreate(t, a, "Write the docs", s2)
		x = mustCreate(t, a, "Key rotation", s2)
	})
	setStatus(t, dir, x, task.StatusDone, false)

	mustMove(t, dir, x, leaf)

	wantStatus(t, boardOf(t, dir), "open leaf", leaf, task.StatusPending)
}

func TestMoveLastOpenChildOutLeavesOldParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)
	var s2 string
	withApp(t, dir, func(a *app.App) { s2 = mustCreate(t, a, "Ship the installer", "") })
	setStatus(t, dir, first, task.StatusDone, false)

	mustMove(t, dir, second, s2)

	b := boardOf(t, dir)
	wantStatus(t, b, "old parent", parent, task.StatusPending)
	wantStatus(t, b, "story above it", story, task.StatusPending)
	wantStatus(t, b, "moved task", second, task.StatusPending)
}

func TestMoveLastChildLeavesParentStatusAlone(t *testing.T) {
	t.Parallel()

	t.Run("open parent", func(t *testing.T) {
		dir := testrepo.New(t)
		var p, c string
		withApp(t, dir, func(a *app.App) {
			p = mustCreate(t, a, "Build authentication", "")
			c = mustCreate(t, a, "Implement JWT tokens", p)
		})
		mustMove(t, dir, c, "")
		wantStatus(t, boardOf(t, dir), "childless parent", p, task.StatusPending)
	})
	t.Run("closed parent", func(t *testing.T) {
		dir := testrepo.New(t)
		var p, c string
		withApp(t, dir, func(a *app.App) {
			p = mustCreate(t, a, "Build authentication", "")
			c = mustCreate(t, a, "Implement JWT tokens", p)
		})
		setStatus(t, dir, p, task.StatusDone, true)
		mustMove(t, dir, c, "")
		wantStatus(t, boardOf(t, dir), "childless parent", p, task.StatusDone)
	})
}

func TestMoveClosedTaskOutLeavesOldParentAlone(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, c string
	withApp(t, dir, func(a *app.App) {
		p = mustCreate(t, a, "Build authentication", "")
		mustCreate(t, a, "Implement JWT tokens", p)
		c = mustCreate(t, a, "Write the docs", p)
	})
	setStatus(t, dir, c, task.StatusDone, false)

	mustMove(t, dir, c, "")

	wantStatus(t, boardOf(t, dir), "old parent", p, task.StatusPending)
}

// The new parent is reopened before the old one is judged, so moving open work
// into a closed sibling does not finish the parent they share.
func TestMoveIntoClosedSiblingDoesNotCloseOldParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, c, q string
	withApp(t, dir, func(a *app.App) {
		p = mustCreate(t, a, "Build authentication", "")
		c = mustCreate(t, a, "Implement JWT tokens", p)
		q = mustCreate(t, a, "Write the docs", p)
		mustCreate(t, a, "API reference", q)
	})
	setStatus(t, dir, q, task.StatusDone, true)

	mustMove(t, dir, c, q)

	b := boardOf(t, dir)
	wantStatus(t, b, "new parent", q, task.StatusInProgress)
	if b.Tasks[p].Status.Closed() {
		t.Errorf("shared parent = %v, want it still open", b.Tasks[p].Status)
	}
}

func TestMoveToCategoryLeavesTheOldParent(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		move func(a *app.App, ref string) error
	}{
		{"category", func(a *app.App, ref string) error { _, err := a.MoveToCategory(ref, "features"); return err }},
		{"root", func(a *app.App, ref string) error { _, _, err := a.Move(ref, ""); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := testrepo.New(t)
			var p, o, c string
			withApp(t, dir, func(a *app.App) {
				newCat(t, a, "features")
				p = mustCreate(t, a, "Build authentication", "")
				o = mustCreate(t, a, "Implement JWT tokens", p)
				c = mustCreate(t, a, "Write the docs", p)
			})
			setStatus(t, dir, c, task.StatusDone, false)

			withApp(t, dir, func(a *app.App) {
				if err := tc.move(a, o); err != nil {
					t.Fatalf("move: %v", err)
				}
			})

			wantStatus(t, boardOf(t, dir), "old parent", p, task.StatusPending)
		})
	}
}

// order pulls a task in under the anchor's parent: the same parent rules
// apply as for move.
func TestOrderPullingOpenWorkUnderClosedParentReopensIt(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var s1, d, x, p2 string
	withApp(t, dir, func(a *app.App) {
		s1 = mustCreate(t, a, "Build authentication", "")
		d = mustCreate(t, a, "Implement JWT tokens", s1)
		p2 = mustCreate(t, a, "Ship the installer", "")
		mustCreate(t, a, "Write the docs", p2)
		x = mustCreate(t, a, "Key rotation", p2)
	})
	setStatus(t, dir, s1, task.StatusDone, true)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Order(d, []string{x}); err != nil {
			t.Fatalf("Order: %v", err)
		}
	})

	wantStatus(t, boardOf(t, dir), "anchor's parent", s1, task.StatusInProgress)
}

func TestOrderPullingLastOpenWorkOutLeavesOldParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, o, c, anchor string
	withApp(t, dir, func(a *app.App) {
		p = mustCreate(t, a, "Build authentication", "")
		o = mustCreate(t, a, "Implement JWT tokens", p)
		c = mustCreate(t, a, "Write the docs", p)
		s2 := mustCreate(t, a, "Ship the installer", "")
		anchor = mustCreate(t, a, "Draft the README", s2)
	})
	setStatus(t, dir, c, task.StatusDone, false)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Order(anchor, []string{o}); err != nil {
			t.Fatalf("Order: %v", err)
		}
	})

	wantStatus(t, boardOf(t, dir), "old parent", p, task.StatusPending)
}

func TestMoveWorkInReviewUnderADoneChainPullsItToReview(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var story, parent, r string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Build authentication", "")
		parent = mustCreate(t, a, "Implement JWT tokens", story)
		r = mustCreate(t, a, "Write the docs", "")
	})
	setStatus(t, dir, story, task.StatusDone, true)
	setStatus(t, dir, r, task.StatusInReview, false)

	var pulled []*task.Task
	withApp(t, dir, func(a *app.App) {
		_, p, err := a.Move(r, parent)
		if err != nil {
			t.Fatalf("Move: %v", err)
		}
		pulled = p
	})

	b := boardOf(t, dir)
	wantStatus(t, b, "new parent", parent, task.StatusInReview)
	wantStatus(t, b, "story above it", story, task.StatusInReview)
	wantStatus(t, b, "moved task", r, task.StatusInReview)
	if got := idsOf(pulled); len(got) != 2 || got[0] != parent || got[1] != story {
		t.Errorf("pulled = %v, want [parent story]", got)
	}
}

func TestAddUnderAParentInReviewPullsItToInProgress(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var story string
	withApp(t, dir, func(a *app.App) { story = mustCreate(t, a, "Build authentication", "") })
	setStatus(t, dir, story, task.StatusInReview, false)

	var c *app.Creation
	withApp(t, dir, func(a *app.App) {
		var err error
		if c, err = a.Create("Implement JWT tokens", story, "", ""); err != nil {
			t.Fatalf("Create: %v", err)
		}
	})

	wantStatus(t, boardOf(t, dir), "story", story, task.StatusInProgress)
	if got := idsOf(c.Pulled); len(got) != 1 || got[0] != story {
		t.Errorf("Pulled = %v, want [story]", got)
	}
	if c.Pulled[0].Status != task.StatusInProgress {
		t.Errorf("Pulled[0] = %v, want the reloaded in-progress task", c.Pulled[0].Status)
	}
}

func TestOrderReturnsThePulledAncestorsAfterTheWrittenTasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var s1, d, x string
	withApp(t, dir, func(a *app.App) {
		s1 = mustCreate(t, a, "Build authentication", "")
		d = mustCreate(t, a, "Implement JWT tokens", s1)
		x = mustCreate(t, a, "Key rotation", "")
	})
	setStatus(t, dir, s1, task.StatusDone, true)

	var got []string
	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(d, []string{x})
		if err != nil {
			t.Fatalf("Order: %v", err)
		}
		got = idsOf(written)
	})

	if len(got) < 2 || got[len(got)-1] != s1 || !slices.Contains(got[:len(got)-1], x) {
		t.Errorf("Order returned %v, want the written tasks (with %s) then the pulled %s", got, x, s1)
	}
	wantStatus(t, boardOf(t, dir), "pulled ancestor", s1, task.StatusInProgress)
}
