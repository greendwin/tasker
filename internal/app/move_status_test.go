package app_test

import (
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// The rules a move follows for parent status are the ones done and reopen
// already cascade with: open work arriving under a closed task reopens the
// chain above it, and a parent whose last open work leaves is finished.

func mustMove(t *testing.T, dir, ref, parentRef string) {
	t.Helper()
	withApp(t, dir, func(a *app.App) {
		if _, err := a.Move(ref, parentRef); err != nil {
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
	dir := testrepo.New(t)
	var s1, d, x string
	withApp(t, dir, func(a *app.App) {
		s1 = mustCreate(t, a, "Build authentication", "")
		d = mustCreate(t, a, "Implement JWT tokens", s1)
		s2 := mustCreate(t, a, "Ship the installer", "")
		mustCreate(t, a, "Write the docs", s2)
		x = mustCreate(t, a, "Key rotation", s2)
	})
	setStatus(t, dir, d, task.StatusDone, false)

	mustMove(t, dir, x, d)

	b := boardOf(t, dir)
	wantStatus(t, b, "new parent", d, task.StatusInProgress)
	wantStatus(t, b, "story above it", s1, task.StatusInProgress)
	wantStatus(t, b, "moved task", x, task.StatusPending)
}

func TestMoveClosedTaskUnderClosedParentChangesNothing(t *testing.T) {
	dir := testrepo.New(t)
	var s1, d, x string
	withApp(t, dir, func(a *app.App) {
		s1 = mustCreate(t, a, "Build authentication", "")
		d = mustCreate(t, a, "Implement JWT tokens", s1)
		s2 := mustCreate(t, a, "Ship the installer", "")
		mustCreate(t, a, "Write the docs", s2)
		x = mustCreate(t, a, "Key rotation", s2)
	})
	setStatus(t, dir, d, task.StatusDone, false)
	setStatus(t, dir, x, task.StatusDone, false)

	mustMove(t, dir, x, d)

	b := boardOf(t, dir)
	wantStatus(t, b, "new parent", d, task.StatusDone)
	wantStatus(t, b, "story above it", s1, task.StatusDone)
}

func TestMoveClosedTaskUnderOpenLeafChangesNothing(t *testing.T) {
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

func TestMoveLastOpenChildOutClosesOldParent(t *testing.T) {
	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)
	var s2 string
	withApp(t, dir, func(a *app.App) { s2 = mustCreate(t, a, "Ship the installer", "") })
	setStatus(t, dir, first, task.StatusDone, false)

	mustMove(t, dir, second, s2)

	b := boardOf(t, dir)
	wantStatus(t, b, "old parent", parent, task.StatusDone)
	wantStatus(t, b, "story above it", story, task.StatusDone)
	wantStatus(t, b, "moved task", second, task.StatusPending)
}

func TestMoveLastChildLeavesParentStatusAlone(t *testing.T) {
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
		setStatus(t, dir, c, task.StatusDone, false)
		mustMove(t, dir, c, "")
		wantStatus(t, boardOf(t, dir), "childless parent", p, task.StatusDone)
	})
}

func TestMoveClosedTaskOutLeavesOldParentAlone(t *testing.T) {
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

func TestMoveToCategoryClosesTheOldParent(t *testing.T) {
	for _, tc := range []struct {
		name string
		move func(a *app.App, ref string) error
	}{
		{"category", func(a *app.App, ref string) error { _, err := a.MoveToCategory(ref, "features"); return err }},
		{"root", func(a *app.App, ref string) error { _, err := a.Move(ref, ""); return err }},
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

			wantStatus(t, boardOf(t, dir), "old parent", p, task.StatusDone)
		})
	}
}

// order pulls a task in under the anchor's parent: the same parent rules
// apply as for move.
func TestOrderPullingOpenWorkUnderClosedParentReopensIt(t *testing.T) {
	dir := testrepo.New(t)
	var s1, d, x, p2 string
	withApp(t, dir, func(a *app.App) {
		s1 = mustCreate(t, a, "Build authentication", "")
		d = mustCreate(t, a, "Implement JWT tokens", s1)
		p2 = mustCreate(t, a, "Ship the installer", "")
		mustCreate(t, a, "Write the docs", p2)
		x = mustCreate(t, a, "Key rotation", p2)
	})
	setStatus(t, dir, d, task.StatusDone, false)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Order(d, []string{x}); err != nil {
			t.Fatalf("Order: %v", err)
		}
	})

	wantStatus(t, boardOf(t, dir), "anchor's parent", s1, task.StatusInProgress)
}

func TestOrderPullingLastOpenWorkOutClosesOldParent(t *testing.T) {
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

	wantStatus(t, boardOf(t, dir), "old parent", p, task.StatusDone)
}
