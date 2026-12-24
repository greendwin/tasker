package app_test

import (
	"errors"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func newCat(t *testing.T, a *app.App, name string) string {
	t.Helper()
	c, err := a.NewCategory(name)
	if err != nil {
		t.Fatalf("NewCategory(%q): %v", name, err)
	}
	return c.ID
}

func TestCreateWithCategoryPrefix(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var catID, id string
	withApp(t, dir, func(a *app.App) {
		catID = newCat(t, a, "Features")
		id = mustCreateCat(t, a, "x", "feat")
	})
	if got := boardOf(t, dir).Tasks[id].Cat; got != catID {
		t.Errorf("Cat = %q, want %q", got, catID)
	}
}

func TestCreateUnknownCategoryRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		_, err := a.Create("x", "", "", "nope")
		var nf *task.CategoryNotFoundError
		if !errors.As(err, &nf) {
			t.Fatalf("err = %v, want *task.CategoryNotFoundError", err)
		}
		if n := len(a.Board().Tasks); n != 0 {
			t.Errorf("board holds %d tasks, want none", n)
		}
	})
}

func TestCreateUnderCategoryParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var catID, id string
	withApp(t, dir, func(a *app.App) {
		catID = newCat(t, a, "Features")
		c, err := a.Create("x", "feat", "", "")
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		id = c.Task.ID
	})
	x := boardOf(t, dir).Tasks[id]
	if x.ParentID != "" || x.Cat != catID {
		t.Errorf("ParentID=%q Cat=%q, want root in %q", x.ParentID, x.Cat, catID)
	}
}

func TestCreateCategoryTwiceRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "Features")
		if _, err := a.Create("x", "feat", "", "feat"); !errors.Is(err, app.ErrCategoryTwice) {
			t.Fatalf("err = %v, want ErrCategoryTwice", err)
		}
	})
}

func TestCreateInLegacyCategoryAfterConversion(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	createRaw(t, dir, "old story", "t:cat:backend", "t:ord:a")
	var id string
	withApp(t, dir, func(a *app.App) {
		id = mustCreateCat(t, a, "x", "legacy:backend")
	})
	b := boardOf(t, dir)
	c, err := b.ResolveCategory("backend")
	if err != nil {
		t.Fatalf("ResolveCategory: %v", err)
	}
	if got := b.Tasks[id].Cat; got != c.ID {
		t.Errorf("Cat = %q, want category %q", got, c.ID)
	}
}

func TestMoveToCategoryFromNested(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var catID, child string
	withApp(t, dir, func(a *app.App) {
		catID = newCat(t, a, "Features")
		story := mustCreate(t, a, "story", "")
		child = mustCreate(t, a, "child", story)
		changed, err := a.MoveToCategory(child, "Features")
		if err != nil || !changed {
			t.Fatalf("MoveToCategory = %v, %v", changed, err)
		}
	})
	c := boardOf(t, dir).Tasks[child]
	if c.ParentID != "" || c.Cat != catID {
		t.Errorf("ParentID=%q Cat=%q, want root in %q", c.ParentID, c.Cat, catID)
	}
}

func TestMoveToCategoryEmptyUngroups(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "Features")
		id = mustCreateCat(t, a, "x", "Features")
		changed, err := a.MoveToCategory(id, "")
		if err != nil || !changed {
			t.Fatalf("MoveToCategory = %v, %v", changed, err)
		}
		if changed, err := a.MoveToCategory(id, ""); err != nil || changed {
			t.Errorf("repeat = %v, %v, want false, nil", changed, err)
		}
	})
	if got := boardOf(t, dir).Tasks[id].Cat; got != "" {
		t.Errorf("Cat = %q, want none", got)
	}
}

func TestMoveToCategoryWritesOnce(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var child string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "Features")
		story := mustCreate(t, a, "story", "")
		child = mustCreate(t, a, "child", story)
	})
	before := opCount(t, dir, child)
	withApp(t, dir, func(a *app.App) {
		if _, err := a.MoveToCategory(child, "Features"); err != nil {
			t.Fatal(err)
		}
	})
	if got := opCount(t, dir, child) - before; got != 1 {
		t.Errorf("operations = %d, want 1", got)
	}
}

func TestMoveParentPrefersTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, x, catID string
	withApp(t, dir, func(a *app.App) {
		p = mustCreate(t, a, "parent", "")
		x = mustCreate(t, a, "x", "")
		alias := a.Board().Tasks[p].Alias
		catID = newCat(t, a, alias)
		if _, _, err := a.Move(x, alias); err != nil {
			t.Fatalf("Move: %v", err)
		}
		if got := a.Board().Tasks[x].ParentID; got != p {
			t.Fatalf("ParentID = %q, want task %q", got, p)
		}
		if _, err := a.MoveToCategory(x, alias); err != nil {
			t.Fatalf("MoveToCategory: %v", err)
		}
		got := a.Board().Tasks[x]
		if got.ParentID != "" || got.Cat != catID {
			t.Errorf("ParentID=%q Cat=%q, want root in %q", got.ParentID, got.Cat, catID)
		}
	})
}

func TestMoveParentFallsBackToCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var x, catID string
	withApp(t, dir, func(a *app.App) {
		catID = newCat(t, a, "Features")
		story := mustCreate(t, a, "story", "")
		x = mustCreate(t, a, "x", story)
		if err := a.CheckMove(x, "feat"); err != nil {
			t.Fatalf("CheckMove: %v", err)
		}
		if changed, _, err := a.Move(x, "feat"); err != nil || !changed {
			t.Fatalf("Move = %v, %v", changed, err)
		}
	})
	got := boardOf(t, dir).Tasks[x]
	if got.ParentID != "" || got.Cat != catID {
		t.Errorf("ParentID=%q Cat=%q, want root in %q", got.ParentID, got.Cat, catID)
	}
}

// a7: a root moved into a category goes after the roots already there, even
// when its own key sorts before theirs.
func TestMoveRootToCategoryAppendsAtTheEnd(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var catID, x, aID, bID string
	withApp(t, dir, func(a *app.App) {
		catID = newCat(t, a, "Features")
		x = mustCreate(t, a, "X", "")
		aID = mustCreateCat(t, a, "A", "Features")
		bID = mustCreateCat(t, a, "B", "Features")
		if _, err := a.MoveToCategory(x, "Features"); err != nil {
			t.Fatalf("MoveToCategory: %v", err)
		}
	})
	var got []string
	for _, r := range boardOf(t, dir).Roots {
		if r.Cat == catID {
			got = append(got, r.ID)
		}
	}
	if want := []string{aID, bID, x}; !equalIDs(got, want) {
		t.Errorf("roots in category = %v, want %v", got, want)
	}
}

func TestMoveRootToItsOwnCategoryKeepsItsPlace(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id, ord string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "Features")
		id = mustCreateCat(t, a, "A", "Features")
		ord = a.Board().Tasks[id].Ord
		changed, err := a.MoveToCategory(id, "Features")
		if err != nil || changed {
			t.Fatalf("MoveToCategory = %v, %v; want false, nil", changed, err)
		}
	})
	if got := boardOf(t, dir).Tasks[id].Ord; got != ord {
		t.Errorf("Ord = %q, want %q", got, ord)
	}
}

// A subtask with a stray category label moved to the root in that very
// category keeps it: the label is neither removed nor re-added.
func TestMoveStrayCategorySubtaskToItsOwnCategoryKeepsIt(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var catID, child string
	withApp(t, dir, func(a *app.App) {
		catID = newCat(t, a, "Features")
		parent := mustCreate(t, a, "parent", "")
		child = mustCreate(t, a, "child", parent)
	})
	setRawLabels(t, dir, child, []string{task.CatPrefix + catID}, nil)

	withApp(t, dir, func(a *app.App) {
		if got := a.Board().Tasks[child].Cat; got != catID {
			t.Fatalf("test setup: child's category = %q, want the stray %q", got, catID)
		}
		if changed, err := a.MoveToCategory(child, "Features"); err != nil || !changed {
			t.Fatalf("MoveToCategory = %v, %v", changed, err)
		}
	})
	c := boardOf(t, dir).Tasks[child]
	if c.ParentID != "" || c.Cat != catID {
		t.Errorf("ParentID=%q Cat=%q, want root in %q", c.ParentID, c.Cat, catID)
	}
}

func equalIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
