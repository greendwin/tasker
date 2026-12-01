package app_test

import (
	"errors"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

// Moving a task under a different story relinks it and gives it a key that
// sorts after that story's existing children — the same key a new task would
// get, since a moved task joins the end of its new sibling list.
func TestMoveReparentsATask(t *testing.T) {
	dir := testrepo.New(t)

	var firstStory, secondStory, otherChild, moved string
	withApp(t, dir, func(a *app.App) {
		firstStory = mustCreate(t, a, "Build authentication", "")
		secondStory = mustCreate(t, a, "Ship the installer", "")
		otherChild = mustCreate(t, a, "Write the docs", secondStory)
		moved = mustCreate(t, a, "Implement JWT tokens", firstStory)
	})

	withApp(t, dir, func(a *app.App) {
		changed, err := a.Move(moved, secondStory)
		if err != nil {
			t.Fatalf("Move: %v", err)
		}
		if !changed {
			t.Fatalf("Move reported false, want true: the parent actually changed")
		}
	})

	b := boardOf(t, dir)
	m := b.Tasks[moved]
	if m.ParentID != secondStory {
		t.Fatalf("ParentID = %q, want %q", m.ParentID, secondStory)
	}
	if other := b.Tasks[otherChild]; m.Ord <= other.Ord {
		t.Errorf("the moved task's key %q does not sort after its new sibling's %q", m.Ord, other.Ord)
	}
}

// With no parentRef at all, a task becomes a root story, keyed after the
// existing roots.
func TestMoveToRootClearsTheParent(t *testing.T) {
	dir := testrepo.New(t)

	var story, firstRoot, moved string
	withApp(t, dir, func(a *app.App) {
		firstRoot = mustCreate(t, a, "Ship the installer", "")
		story = mustCreate(t, a, "Build authentication", "")
		moved = mustCreate(t, a, "Implement JWT tokens", story)
	})

	withApp(t, dir, func(a *app.App) {
		changed, err := a.Move(moved, "")
		if err != nil {
			t.Fatalf("Move: %v", err)
		}
		if !changed {
			t.Fatalf("Move reported false, want true")
		}
	})

	b := boardOf(t, dir)
	m := b.Tasks[moved]
	if m.ParentID != "" {
		t.Fatalf("ParentID = %q, want empty: moved to root", m.ParentID)
	}
	if first := b.Tasks[firstRoot]; m.Ord <= first.Ord {
		t.Errorf("the moved task's key %q does not sort after the existing root's %q", m.Ord, first.Ord)
	}
}

// A move writes exactly one operation against the moved task: the parent
// change and the order-key change are one SetLabels call, not two.
func TestMoveIsOneOperation(t *testing.T) {
	dir := testrepo.New(t)

	var firstStory, secondStory, moved string
	withApp(t, dir, func(a *app.App) {
		firstStory = mustCreate(t, a, "Build authentication", "")
		secondStory = mustCreate(t, a, "Ship the installer", "")
		moved = mustCreate(t, a, "Implement JWT tokens", firstStory)
	})

	before := operationCount(t, dir, moved)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Move(moved, secondStory); err != nil {
			t.Fatalf("Move: %v", err)
		}
	})

	after := operationCount(t, dir, moved)
	if got := after - before; got != 1 {
		t.Errorf("the move added %d operations, want exactly 1", got)
	}
}

// A move that asks for the parent the task already has writes nothing and
// says so, rather than rewriting a key that was already right.
func TestMoveToTheSameParentWritesNothing(t *testing.T) {
	dir := testrepo.New(t)

	var story, moved string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Build authentication", "")
		moved = mustCreate(t, a, "Implement JWT tokens", story)
	})
	before := boardOf(t, dir).Tasks[moved].Ord
	ops := operationCount(t, dir, moved)

	withApp(t, dir, func(a *app.App) {
		changed, err := a.Move(moved, story)
		if err != nil {
			t.Fatalf("Move: %v", err)
		}
		if changed {
			t.Errorf("Move reported true, want false: the task already has that parent")
		}
	})

	if got := boardOf(t, dir).Tasks[moved].Ord; got != before {
		t.Errorf("Ord = %q, want it untouched at %q", got, before)
	}
	if got := operationCount(t, dir, moved); got != ops {
		t.Errorf("the no-op move wrote %d operations, want 0", got-ops)
	}
}

// A subtask is already as deep as the hierarchy goes; it cannot take a parent
// that is itself at the same depth.
func TestMoveRefusesToNestPastThreeLevels(t *testing.T) {
	dir := testrepo.New(t)

	_, _, subtask, _ := seedTree(t, dir)

	var otherSubtask string
	withApp(t, dir, func(a *app.App) {
		otherStory := mustCreate(t, a, "Ship the installer", "")
		otherTask := mustCreate(t, a, "Write the docs", otherStory)
		otherSubtask = mustCreate(t, a, "Draft the README", otherTask)
	})

	withApp(t, dir, func(a *app.App) {
		_, err := a.Move(subtask, otherSubtask)
		if !errors.Is(err, app.ErrTooDeep) {
			t.Fatalf("Move err = %v, want ErrTooDeep", err)
		}
	})
}

// The moved task itself would fit under the new parent, but a subtask of its
// own would not: the whole subtree is what has to fit, not just the task
// named.
func TestMoveRefusesWhenTheMovedSubtreeWouldNotFit(t *testing.T) {
	dir := testrepo.New(t)

	var story, otherStory string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Build authentication", "")
		child := mustCreate(t, a, "Implement JWT tokens", story)
		_ = mustCreate(t, a, "RS256 signing", child)
		otherStory = mustCreate(t, a, "Ship the installer", "")
	})

	withApp(t, dir, func(a *app.App) {
		_, err := a.Move(story, otherStory)
		if !errors.Is(err, app.ErrSubtreeTooDeep) {
			t.Fatalf("Move err = %v, want ErrSubtreeTooDeep", err)
		}
	})
}

// Moving a task under itself, under its direct child, or under a grandchild
// would all break the tree into a cycle; none of them write anything.
func TestMoveRefusesAMoveUnderItsOwnDescendant(t *testing.T) {
	dir := testrepo.New(t)

	var story, task2, subtask string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Build authentication", "")
		task2 = mustCreate(t, a, "Implement JWT tokens", story)
		subtask = mustCreate(t, a, "RS256 signing", task2)
	})

	cases := map[string]string{
		"itself":     story,
		"child":      task2,
		"grandchild": subtask,
	}
	for name, parent := range cases {
		t.Run(name, func(t *testing.T) {
			withApp(t, dir, func(a *app.App) {
				_, err := a.Move(story, parent)
				if !errors.Is(err, app.ErrMoveUnderSelf) {
					t.Fatalf("Move err = %v, want ErrMoveUnderSelf", err)
				}
			})
		})
	}

	b := boardOf(t, dir)
	if b.Tasks[story].ParentID != "" {
		t.Errorf("the story's parent changed, want it untouched")
	}
}

// Only a root story has a category; a story moved under a task loses it in
// the same operation that moves it.
func TestMovingAStoryUnderATaskDropsItsCategory(t *testing.T) {
	dir := testrepo.New(t)

	var story, otherStory, task2 string
	withApp(t, dir, func(a *app.App) {
		otherStory = mustCreate(t, a, "Ship the installer", "")
		task2 = mustCreate(t, a, "Write the docs", otherStory)
		story = mustCreateCat(t, a, "Build authentication", "backend")
	})
	moved := story

	withApp(t, dir, func(a *app.App) {
		changed, err := a.Move(moved, task2)
		if err != nil {
			t.Fatalf("Move: %v", err)
		}
		if !changed {
			t.Fatalf("Move reported false, want true")
		}
	})

	b := boardOf(t, dir)
	if got := b.Tasks[story].Cat; got != "" {
		t.Errorf("Cat = %q, want cleared", got)
	}
	if got := b.Tasks[story].ParentID; got != task2 {
		t.Errorf("ParentID = %q, want %q", got, task2)
	}
}

// CheckMove answers every refusal Move does, without writing anything, so a
// command can validate every reference it was given before the first write.
func TestCheckMoveAgreesWithMove(t *testing.T) {
	dir := testrepo.New(t)

	var story, task2, subtask, otherSubtask string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Build authentication", "")
		task2 = mustCreate(t, a, "Implement JWT tokens", story)
		subtask = mustCreate(t, a, "RS256 signing", task2)
		otherStory := mustCreate(t, a, "Ship the installer", "")
		otherTask := mustCreate(t, a, "Write the docs", otherStory)
		otherSubtask = mustCreate(t, a, "Draft the README", otherTask)
	})

	cases := []struct {
		name      string
		ref       string
		parentRef string
		want      error
	}{
		{"too deep", subtask, otherSubtask, app.ErrTooDeep},
		{"under self", story, story, app.ErrMoveUnderSelf},
		{"under child", story, task2, app.ErrMoveUnderSelf},
		{"under grandchild", story, subtask, app.ErrMoveUnderSelf},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := boardOf(t, dir)

			withApp(t, dir, func(a *app.App) {
				if err := a.CheckMove(c.ref, c.parentRef); !errors.Is(err, c.want) {
					t.Fatalf("CheckMove err = %v, want %v", err, c.want)
				}
			})

			after := boardOf(t, dir)
			for id, bt := range before.Tasks {
				if after.Tasks[id].ParentID != bt.ParentID || after.Tasks[id].Ord != bt.Ord {
					t.Errorf("task %s changed after a refused CheckMove, want untouched", id)
				}
			}
		})
	}
}

// operationCount reads a task's operation count through a second Open, the way
// a test has to in order to see what internal/gitbug alone can see.
func operationCount(t *testing.T, dir, id string) int {
	t.Helper()

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("gitbug.Open: %v", err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()

	n, err := r.OperationCount(id)
	if err != nil {
		t.Fatalf("OperationCount(%s): %v", id, err)
	}
	return n
}

// mustCreateCat is mustCreate for a root story with a category, for the one
// test that needs it.
func mustCreateCat(t *testing.T, a *app.App, title, cat string) string {
	t.Helper()

	c, err := a.Create(title, "", "", cat)
	if err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
	return c.Task.ID
}

// j6: a task moved out to the root takes the category of the story it came
// from, so it stays in the group it was listed under.
func TestMoveToRootTakesTheStorysCategory(t *testing.T) {
	dir := testrepo.New(t)

	var moved string
	withApp(t, dir, func(a *app.App) {
		story := mustCreateCat(t, a, "Build authentication", "features")
		moved = mustCreate(t, a, "Implement JWT tokens", story)
		if _, err := a.Move(moved, ""); err != nil {
			t.Fatalf("Move: %v", err)
		}
	})

	m := boardOf(t, dir).Tasks[moved]
	if m.ParentID != "" || m.Cat != "features" {
		t.Errorf("ParentID = %q, Cat = %q; want a root in features", m.ParentID, m.Cat)
	}
}

func TestMoveSubtaskToRootTakesTheRootStorysCategory(t *testing.T) {
	dir := testrepo.New(t)

	var moved string
	withApp(t, dir, func(a *app.App) {
		story := mustCreateCat(t, a, "Build authentication", "features")
		mid := mustCreate(t, a, "Implement JWT tokens", story)
		moved = mustCreate(t, a, "RS256 signing", mid)
		if _, err := a.Move(moved, ""); err != nil {
			t.Fatalf("Move: %v", err)
		}
	})

	if got := boardOf(t, dir).Tasks[moved].Cat; got != "features" {
		t.Errorf("Cat = %q, want features", got)
	}
}

func TestMoveToRootFromUncategorisedStoryHasNoCategory(t *testing.T) {
	dir := testrepo.New(t)

	var moved string
	withApp(t, dir, func(a *app.App) {
		story := mustCreate(t, a, "Build authentication", "")
		moved = mustCreate(t, a, "Implement JWT tokens", story)
		if _, err := a.Move(moved, ""); err != nil {
			t.Fatalf("Move: %v", err)
		}
	})

	if got := boardOf(t, dir).Tasks[moved].Cat; got != "" {
		t.Errorf("Cat = %q, want none", got)
	}
}
