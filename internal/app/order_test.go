package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// Grouping a task after an anchor leaves every other sibling where it was:
// only the moved task's key changes.
func TestOrderGroupsTheMovedTasksAfterTheAnchor(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var ra, rb, rc, rd string
	withApp(t, dir, func(a *app.App) {
		ra = mustCreate(t, a, "A", "")
		rb = mustCreate(t, a, "B", "")
		rc = mustCreate(t, a, "C", "")
		rd = mustCreate(t, a, "D", "")
	})

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(rc, []string{ra})
		if err != nil {
			t.Fatalf("Order: %v", err)
		}
		if !slices.Equal(idsOf(written), []string{ra}) {
			t.Fatalf("Order wrote %v, want just %v", idsOf(written), []string{ra})
		}
	})

	b := boardOf(t, dir)
	if got, want := idsOf(b.Roots), []string{rb, rc, ra, rd}; !slices.Equal(got, want) {
		t.Fatalf("Roots = %v, want %v", got, want)
	}
}

// Several moved tasks keep the order they were named in, spliced in as a
// block right after the anchor.
func TestOrderKeepsTheOrderTheTasksWereNamedIn(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var ra, rb, rc, rd string
	withApp(t, dir, func(a *app.App) {
		ra = mustCreate(t, a, "A", "")
		rb = mustCreate(t, a, "B", "")
		rc = mustCreate(t, a, "C", "")
		rd = mustCreate(t, a, "D", "")
	})

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Order(ra, []string{rd, rb}); err != nil {
			t.Fatalf("Order: %v", err)
		}
	})

	b := boardOf(t, dir)
	if got, want := idsOf(b.Roots), []string{ra, rd, rb, rc}; !slices.Equal(got, want) {
		t.Fatalf("Roots = %v, want %v", got, want)
	}
}

// Order writes only the tasks whose key, parent or category actually
// changes: an untouched sibling's operation log is not a place a reorder
// leaves a mark.
func TestOrderWritesOnlyTheTasksThatMoved(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var ra, rb, rc, rd string
	withApp(t, dir, func(a *app.App) {
		ra = mustCreate(t, a, "A", "")
		rb = mustCreate(t, a, "B", "")
		rc = mustCreate(t, a, "C", "")
		rd = mustCreate(t, a, "D", "")
	})
	beforeB := operationCount(t, dir, rb)
	beforeD := operationCount(t, dir, rd)

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(ra, []string{rc})
		if err != nil {
			t.Fatalf("Order: %v", err)
		}
		if !slices.Equal(idsOf(written), []string{rc}) {
			t.Fatalf("Order returned %v, want just %v", idsOf(written), []string{rc})
		}
	})

	if got := operationCount(t, dir, rb); got != beforeB {
		t.Errorf("b took %d operations, want 0: it did not move", got-beforeB)
	}
	if got := operationCount(t, dir, rd); got != beforeD {
		t.Errorf("d took %d operations, want 0: it did not move", got-beforeD)
	}
}

// An order that already holds — the moved task is already directly after the
// anchor, with the key PlaceAfter would give it unchanged — writes nothing
// at all: not the anchor, not the moved task, not any other sibling. Unlike
// TestOrderWritesOnlyTheTasksThatMoved, where one of two named tasks still
// takes a real write, every reference named here is already exactly where
// it was asked to go.
func TestOrderAlreadyHoldingWritesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var ra, rb, rc, rd string
	withApp(t, dir, func(a *app.App) {
		ra = mustCreate(t, a, "A", "")
		rb = mustCreate(t, a, "B", "")
		rc = mustCreate(t, a, "C", "")
		rd = mustCreate(t, a, "D", "")
	})
	// b was created right after a, so asking to group b after a is asking
	// for the arrangement the board already has.
	beforeA := operationCount(t, dir, ra)
	beforeB := operationCount(t, dir, rb)
	beforeC := operationCount(t, dir, rc)
	beforeD := operationCount(t, dir, rd)

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(ra, []string{rb})
		if err != nil {
			t.Fatalf("Order: %v", err)
		}
		if written != nil {
			t.Errorf("Order returned %v, want nil: nothing should have moved", idsOf(written))
		}
	})

	if got := operationCount(t, dir, ra); got != beforeA {
		t.Errorf("anchor a took %d operations, want 0", got-beforeA)
	}
	if got := operationCount(t, dir, rb); got != beforeB {
		t.Errorf("b took %d operations, want 0", got-beforeB)
	}
	if got := operationCount(t, dir, rc); got != beforeC {
		t.Errorf("c took %d operations, want 0: it did not move", got-beforeC)
	}
	if got := operationCount(t, dir, rd); got != beforeD {
		t.Errorf("d took %d operations, want 0: it did not move", got-beforeD)
	}

	b := boardOf(t, dir)
	if got, want := idsOf(b.Roots), []string{ra, rb, rc, rd}; !slices.Equal(got, want) {
		t.Fatalf("Roots = %v, want %v", got, want)
	}
}

// A task named from another parent is reparented under the anchor's parent
// and placed after it, in the same SetLabels call that carries its new key —
// not a move followed by a separate reorder. The depth and cycle rules
// CheckMove applies still bind an Order the same way they bind a Move, and
// refuse it the same way.
func TestOrderPullsInATaskFromAnotherParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var storyX, taskUnderX, storyY, anchorUnderY, otherUnderY string
	withApp(t, dir, func(a *app.App) {
		storyX = mustCreate(t, a, "Build authentication", "")
		taskUnderX = mustCreate(t, a, "Implement JWT tokens", storyX)
		storyY = mustCreate(t, a, "Ship the installer", "")
		anchorUnderY = mustCreate(t, a, "Write the docs", storyY)
		otherUnderY = mustCreate(t, a, "Draft the README", storyY)
	})

	before := operationCount(t, dir, taskUnderX)

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(anchorUnderY, []string{taskUnderX})
		if err != nil {
			t.Fatalf("Order: %v", err)
		}
		if !slices.Equal(idsOf(written), []string{taskUnderX}) {
			t.Fatalf("Order wrote %v, want just %v", idsOf(written), []string{taskUnderX})
		}
	})

	b := boardOf(t, dir)
	if got := b.Tasks[taskUnderX].ParentID; got != storyY {
		t.Fatalf("ParentID = %q, want %q: reparented under the anchor's story", got, storyY)
	}
	if got, want := idsOf(b.Children[storyY]), []string{anchorUnderY, taskUnderX, otherUnderY}; !slices.Equal(got, want) {
		t.Fatalf("children of %s = %v, want %v", storyY, got, want)
	}
	if got := operationCount(t, dir, taskUnderX) - before; got != 1 {
		t.Errorf("pulling the task in took %d operations, want exactly 1", got)
	}
}

// Naming the same task twice — by repeating an alias, or by alias and by id
// prefix for the same task — must not cost it two writes: resolveAll
// deduplicates before writeOrder ever sees the list, so the second mention is
// silently dropped rather than producing a second SetLabels call racing the
// first. A board that took two writes against one task here would leave two
// distinct t:ord: labels on it for the next Heal to find and report.
func TestOrderDeduplicatesARepeatedReference(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var ra, rb, rc string
	withApp(t, dir, func(a *app.App) {
		ra = mustCreate(t, a, "A", "")
		rb = mustCreate(t, a, "B", "")
		rc = mustCreate(t, a, "C", "")
	})
	before := operationCount(t, dir, rc)

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(ra, []string{rc, rc})
		if err != nil {
			t.Fatalf("Order: %v", err)
		}
		if !slices.Equal(idsOf(written), []string{rc}) {
			t.Fatalf("Order wrote %v, want just %v", idsOf(written), []string{rc})
		}
	})

	if got := operationCount(t, dir, rc) - before; got != 1 {
		t.Errorf("c took %d operations, want exactly 1", got)
	}

	b := boardOf(t, dir)
	if len(b.Repairs) != 0 {
		t.Errorf("Repairs = %+v, want none: a repeated reference must leave a healthy board", b.Repairs)
	}
	if got, want := idsOf(b.Roots), []string{ra, rc, rb}; !slices.Equal(got, want) {
		t.Fatalf("Roots = %v, want %v", got, want)
	}
}

// Two siblings sharing one t:ord: key — as concurrent inserts from two
// worktrees produce — leave PlaceAfter no room to assign a key one at a time:
// the fallback renormalises the whole sibling set, writing one operation per
// task whose key actually changed, with the resulting keys distinct and
// ascending.
func TestOrderRenormalisesASiblingSetWithNoRoom(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	p := createWithOrd(t, dir, "P", "m")
	q := createWithOrd(t, dir, "Q", "m")
	if q < p {
		p, q = q, p
	}
	var w string
	withApp(t, dir, func(a *app.App) {
		w = mustCreate(t, a, "W", "")
	})

	before := map[string]int{
		p: operationCount(t, dir, p),
		q: operationCount(t, dir, q),
		w: operationCount(t, dir, w),
	}

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(p, []string{w})
		if err != nil {
			t.Fatalf("Order: %v", err)
		}
		if len(written) != 3 {
			t.Fatalf("Order wrote %d tasks, want all 3 renormalised siblings", len(written))
		}
	})

	b := boardOf(t, dir)
	if got, want := idsOf(b.Roots), []string{p, w, q}; !slices.Equal(got, want) {
		t.Fatalf("Roots = %v, want %v", got, want)
	}

	prev := ""
	for _, id := range []string{p, w, q} {
		ord := b.Tasks[id].Ord
		if ord <= prev {
			t.Fatalf("order keys are not strictly ascending: %q then %q", prev, ord)
		}
		prev = ord
	}

	for id, n := range before {
		if got := operationCount(t, dir, id) - n; got != 1 {
			t.Errorf("task %s took %d operations, want exactly 1", id, got)
		}
	}
}

// A task created through gitbug.Repo.Create with no t:ord: label at all —
// a plain `git bug` bug — is no special case here: Heal gives it a key
// before Order ever looks at it, whether it is named as the anchor or as a
// moved task.
func TestOrderPlacesAnUnkeyedTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var ra, rb string
	withApp(t, dir, func(a *app.App) {
		ra = mustCreate(t, a, "A", "")
		rb = mustCreate(t, a, "B", "")
	})
	bareAnchor := createBare(t, dir, "Bare anchor")

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(bareAnchor, []string{ra})
		if err != nil {
			t.Fatalf("Order with an unkeyed anchor: %v", err)
		}
		if len(written) == 0 {
			t.Fatalf("Order wrote nothing, want the healed anchor's key to let it place a task after it")
		}
	})

	b := boardOf(t, dir)
	if b.Tasks[bareAnchor].Ord == "" {
		t.Fatalf("the unkeyed anchor still has no order key after Heal")
	}
	idx := slices.Index(idsOf(b.Roots), bareAnchor)
	if idx < 0 || idx+1 >= len(b.Roots) || b.Roots[idx+1].ID != ra {
		t.Fatalf("Roots = %v, want %s directly after %s", idsOf(b.Roots), ra, bareAnchor)
	}

	bareMoved := createBare(t, dir, "Bare moved")
	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(rb, []string{bareMoved})
		if err != nil {
			t.Fatalf("Order with an unkeyed moved task: %v", err)
		}
		if len(written) == 0 {
			t.Fatalf("Order wrote nothing for the unkeyed moved task")
		}
	})

	b = boardOf(t, dir)
	idx2 := slices.Index(idsOf(b.Roots), rb)
	if idx2 < 0 || idx2+1 >= len(b.Roots) || b.Roots[idx2+1].ID != bareMoved {
		t.Fatalf("Roots = %v, want %s directly after %s", idsOf(b.Roots), bareMoved, rb)
	}
}

// OrderFront takes its sibling set from the first task named, the same way
// Order takes it from an explicit anchor, and leads every other sibling with
// the named tasks in the order given.
func TestOrderFrontLeadsTheSiblings(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var ra, rb, rc, rd string
	withApp(t, dir, func(a *app.App) {
		ra = mustCreate(t, a, "A", "")
		rb = mustCreate(t, a, "B", "")
		rc = mustCreate(t, a, "C", "")
		rd = mustCreate(t, a, "D", "")
	})

	withApp(t, dir, func(a *app.App) {
		written, err := a.OrderFront([]string{rc, rb})
		if err != nil {
			t.Fatalf("OrderFront: %v", err)
		}
		if !slices.Equal(idsOf(written), []string{rc, rb}) {
			t.Fatalf("OrderFront wrote %v, want %v", idsOf(written), []string{rc, rb})
		}
	})

	b := boardOf(t, dir)
	if got, want := idsOf(b.Roots), []string{rc, rb, ra, rd}; !slices.Equal(got, want) {
		t.Fatalf("Roots = %v, want %v", got, want)
	}
}

// An anchor with nothing to place after it is not an instruction: Order
// refuses it before writing anything.
func TestOrderRefusesAnAnchorWithNothingToPlace(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var ra string
	withApp(t, dir, func(a *app.App) { ra = mustCreate(t, a, "A", "") })
	ops := operationCount(t, dir, ra)

	withApp(t, dir, func(a *app.App) {
		_, err := a.Order(ra, nil)
		if !errors.Is(err, app.ErrNothingToOrder) {
			t.Fatalf("Order err = %v, want ErrNothingToOrder", err)
		}
	})

	if got := operationCount(t, dir, ra); got != ops {
		t.Errorf("operation count changed by %d, want 0", got-ops)
	}
}

// Naming the anchor among the tasks moved after it — "order l1 l1" — is
// refused with a message that names the anchor and says what to do instead,
// not task.ErrNotSibling's internal precondition.
func TestOrderRefusesAnAnchorAmongTheMoved(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var ra string
	withApp(t, dir, func(a *app.App) { ra = mustCreate(t, a, "A", "") })
	ops := operationCount(t, dir, ra)

	withApp(t, dir, func(a *app.App) {
		_, err := a.Order(ra, []string{ra})
		if !errors.Is(err, app.ErrAnchorIsMoving) {
			t.Fatalf("Order err = %v, want ErrAnchorIsMoving", err)
		}
		if !strings.Contains(err.Error(), ra) {
			t.Errorf("error %q does not name the anchor %q", err.Error(), ra)
		}
		if strings.Contains(err.Error(), "sibling set") {
			t.Errorf("error %q leaks task.ErrNotSibling's internal wording", err.Error())
		}
	})

	if got := operationCount(t, dir, ra); got != ops {
		t.Errorf("operation count changed by %d, want 0", got-ops)
	}
}

// createWithOrd writes a root task carrying an explicit t:ord: label, which
// is how a test engineers two siblings sharing one key — the state
// concurrent inserts from two worktrees produce, and app.Create alone never
// does.
func createWithOrd(t *testing.T, dir, title, ord string) string {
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

	id, err := r.Create(title, "", []string{task.OrdPrefix + ord})
	if err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
	return id
}

// createBare writes a root task with no labels at all — a plain `git bug`
// bug, with no t:ord: and no alias — which is the one shape app.Create never
// produces on its own.
func createBare(t *testing.T, dir, title string) string {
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

	id, err := r.Create(title, "", nil)
	if err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
	return id
}

// A task that Order pulls out to the root lands directly after its anchor,
// so it joins the anchor's category group rather than (uncategorized).
func TestOrderToRootTakesTheAnchorsCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var child string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "features")
		story := mustCreateCat(t, a, "Build authentication", "features")
		child = mustCreate(t, a, "Implement JWT tokens", story)
		if _, err := a.Order(story, []string{child}); err != nil {
			t.Fatalf("Order: %v", err)
		}
	})

	if c := boardOf(t, dir).Tasks[child]; c.ParentID != "" || catNameOf(boardOf(t, dir), c) != "features" {
		t.Errorf("ParentID = %q, category = %q; want a root in features", c.ParentID, catNameOf(boardOf(t, dir), c))
	}
}

func TestOrderFrontToRootTakesTheLeadsCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var child string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "features")
		story := mustCreateCat(t, a, "Build authentication", "features")
		child = mustCreate(t, a, "Implement JWT tokens", story)
		if _, err := a.OrderFront([]string{story, child}); err != nil {
			t.Fatalf("OrderFront: %v", err)
		}
	})

	if c := boardOf(t, dir).Tasks[child]; c.ParentID != "" || catNameOf(boardOf(t, dir), c) != "features" {
		t.Errorf("ParentID = %q, category = %q; want a root in features", c.ParentID, catNameOf(boardOf(t, dir), c))
	}
}

// i8: the root sibling set is the anchor's (or lead's) own category, so a
// placement that already holds within it writes nothing, whatever stories of
// other categories sit between in board order.
func TestOrderFrontRootAlreadyFirstInItsCategoryWritesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var s1, s2 string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "one")
		newCat(t, a, "two")
		s1 = mustCreateCat(t, a, "S1", "one")
		s2 = mustCreateCat(t, a, "S2", "two")
	})
	before1, before2 := operationCount(t, dir, s1), operationCount(t, dir, s2)

	withApp(t, dir, func(a *app.App) {
		written, err := a.OrderFront([]string{s2})
		if err != nil {
			t.Fatalf("OrderFront: %v", err)
		}
		if written != nil {
			t.Errorf("OrderFront returned %v, want nil", idsOf(written))
		}
	})

	if got := operationCount(t, dir, s1); got != before1 {
		t.Errorf("S1 took %d operations, want 0", got-before1)
	}
	if got := operationCount(t, dir, s2); got != before2 {
		t.Errorf("S2 took %d operations, want 0", got-before2)
	}
}

func TestOrderAfterAcrossAnotherCategorysRootWritesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var x, y, s2 string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "one")
		newCat(t, a, "two")
		x = mustCreateCat(t, a, "X", "two")
		y = mustCreateCat(t, a, "Y", "one")
		s2 = mustCreateCat(t, a, "S2", "two")
	})
	beforeX, beforeY, beforeS := operationCount(t, dir, x), operationCount(t, dir, y), operationCount(t, dir, s2)

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(x, []string{s2})
		if err != nil {
			t.Fatalf("Order: %v", err)
		}
		if written != nil {
			t.Errorf("Order returned %v, want nil", idsOf(written))
		}
	})

	for _, c := range []struct {
		name, id string
		before   int
	}{{"X", x, beforeX}, {"Y", y, beforeY}, {"S2", s2, beforeS}} {
		if got := operationCount(t, dir, c.id); got != c.before {
			t.Errorf("%s took %d operations, want 0", c.name, got-c.before)
		}
	}
}

// A story moved in from another category and placed first still writes.
func TestOrderFrontPullsAStoryFromAnotherCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var s2, s3 string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "one")
		newCat(t, a, "two")
		s2 = mustCreateCat(t, a, "S2", "two")
		s3 = mustCreateCat(t, a, "S3", "one")
	})

	withApp(t, dir, func(a *app.App) {
		if _, err := a.MoveToCategory(s3, "two"); err != nil {
			t.Fatalf("MoveToCategory: %v", err)
		}
		written, err := a.OrderFront([]string{s3})
		if err != nil {
			t.Fatalf("OrderFront: %v", err)
		}
		if !slices.Equal(idsOf(written), []string{s3}) {
			t.Errorf("OrderFront wrote %v, want just %v", idsOf(written), []string{s3})
		}
	})

	b := boardOf(t, dir)
	var inTwo []string
	for _, r := range b.Roots {
		if r.CatToWrite() == b.Tasks[s3].CatToWrite() {
			inTwo = append(inTwo, r.ID)
		}
	}
	if want := []string{s3, s2}; !slices.Equal(inTwo, want) {
		t.Fatalf("roots in two = %v, want %v", inTwo, want)
	}
}

func TestOrderFrontUncategorisedGroup(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var u1, c1, u2 string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "one")
		u1 = mustCreate(t, a, "U1", "")
		c1 = mustCreateCat(t, a, "C1", "one")
		u2 = mustCreate(t, a, "U2", "")
	})
	beforeU1, beforeC1, beforeU2 := operationCount(t, dir, u1), operationCount(t, dir, c1), operationCount(t, dir, u2)

	withApp(t, dir, func(a *app.App) {
		// U1 leads the uncategorised group already; U2 follows it.
		written, err := a.OrderFront([]string{u1, u2})
		if err != nil {
			t.Fatalf("OrderFront: %v", err)
		}
		if written != nil {
			t.Errorf("OrderFront returned %v, want nil", idsOf(written))
		}
	})

	if operationCount(t, dir, u1) != beforeU1 || operationCount(t, dir, c1) != beforeC1 || operationCount(t, dir, u2) != beforeU2 {
		t.Errorf("a task was written, want none")
	}
}

// A story filed under an unreadable category is in that stub's group: it is
// ordered within it, not against the other categories' stories.
func TestOrderFrontStubGroupIsACategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var a1, s1, s2, cat string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "one")
		cat = newCat(t, a, "two")
		a1 = mustCreateCat(t, a, "A1", "one")
		s1 = mustCreateCat(t, a, "S1", "two")
		s2 = mustCreateCat(t, a, "S2", "two")
	})
	testrepo.MakeNewer(t, dir, cat)
	if c := boardOf(t, dir).Tasks[s1]; c.CatID != task.UnreadableGroup {
		t.Fatalf("S1 CatID = %q, want the unreadable group", c.CatID)
	}
	before := []int{operationCount(t, dir, a1), operationCount(t, dir, s1), operationCount(t, dir, s2)}

	withApp(t, dir, func(a *app.App) {
		written, err := a.OrderFront([]string{s1})
		if err != nil {
			t.Fatalf("OrderFront: %v", err)
		}
		if written != nil {
			t.Errorf("OrderFront returned %v, want nil", idsOf(written))
		}
	})

	for i, id := range []string{a1, s1, s2} {
		if got := operationCount(t, dir, id); got != before[i] {
			t.Errorf("task %d took %d operations, want 0", i, got-before[i])
		}
	}
}

// e9: a root story named to order that sits in another category joins the
// anchor's, and is placed after it.
func TestOrderMovesARootStoryIntoTheAnchorsCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var x, s1 string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "one")
		newCat(t, a, "two")
		x = mustCreateCat(t, a, "X", "two")
		s1 = mustCreateCat(t, a, "S1", "one")
	})

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(s1, []string{x})
		if err != nil {
			t.Fatalf("Order: %v", err)
		}
		if !slices.Equal(idsOf(written), []string{x}) {
			t.Errorf("Order wrote %v, want just %v", idsOf(written), []string{x})
		}
	})

	b := boardOf(t, dir)
	if got := catNameOf(b, b.Tasks[x]); got != "one" {
		t.Errorf("X category = %q, want one", got)
	}
	var inOne []string
	for _, r := range b.Roots {
		if r.CatToWrite() == b.Tasks[s1].CatToWrite() {
			inOne = append(inOne, r.ID)
		}
	}
	if want := []string{s1, x}; !slices.Equal(inOne, want) {
		t.Errorf("roots in one = %v, want %v", inOne, want)
	}
}

func TestOrderFrontMovesARootStoryIntoTheLeadsCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var s1, x string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "one")
		newCat(t, a, "two")
		s1 = mustCreateCat(t, a, "S1", "one")
		x = mustCreateCat(t, a, "X", "two")
	})

	withApp(t, dir, func(a *app.App) {
		// X leads, so S1 joins X's category.
		if _, err := a.OrderFront([]string{x, s1}); err != nil {
			t.Fatalf("OrderFront: %v", err)
		}
	})

	b := boardOf(t, dir)
	if got := catNameOf(b, b.Tasks[s1]); got != "two" {
		t.Errorf("S1 category = %q, want two", got)
	}
	var inTwo []string
	for _, r := range b.Roots {
		if r.CatToWrite() == b.Tasks[x].CatToWrite() {
			inTwo = append(inTwo, r.ID)
		}
	}
	if want := []string{x, s1}; !slices.Equal(inTwo, want) {
		t.Errorf("roots in two = %v, want %v", inTwo, want)
	}
}

func TestOrderMovesARootStoryIntoTheUncategorisedGroup(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var x, u1 string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "one")
		x = mustCreateCat(t, a, "X", "one")
		u1 = mustCreate(t, a, "U1", "")
	})

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(u1, []string{x})
		if err != nil {
			t.Fatalf("Order: %v", err)
		}
		if !slices.Equal(idsOf(written), []string{x}) {
			t.Errorf("Order wrote %v, want just %v", idsOf(written), []string{x})
		}
	})

	b := boardOf(t, dir)
	if c := b.Tasks[x]; c.Cat != "" || c.CatToWrite() != "" {
		t.Errorf("X category = %q, want none", c.Cat)
	}
	var uncategorised []string
	for _, r := range b.Roots {
		if r.CatToWrite() == "" {
			uncategorised = append(uncategorised, r.ID)
		}
	}
	if want := []string{u1, x}; !slices.Equal(uncategorised, want) {
		t.Errorf("uncategorised roots = %v, want %v", uncategorised, want)
	}
}

// A stub is never written to: ordering one into another category is refused.
func TestOrderRefusesAStubMovedIntoAnotherCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var stub, s1 string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "one")
		stub = mustCreate(t, a, "Stub", "")
		s1 = mustCreateCat(t, a, "S1", "one")
	})
	before := operationCount(t, dir, stub)
	restore := testrepo.MakeNewer(t, dir, stub)

	withApp(t, dir, func(a *app.App) {
		_, err := a.Order(s1, []string{stub})
		var ue *task.UnreadableError
		if !errors.As(err, &ue) {
			t.Fatalf("Order error = %v, want an UnreadableError", err)
		}
	})

	restore()
	if got := operationCount(t, dir, stub); got != before {
		t.Errorf("the stub took %d operations, want 0", got-before)
	}
}

// One mover already in the anchor's category stays put; the other joins it.
func TestOrderMixedMoversOnlyMovesTheOtherCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var s1, m1, x string
	withApp(t, dir, func(a *app.App) {
		newCat(t, a, "one")
		newCat(t, a, "two")
		s1 = mustCreateCat(t, a, "S1", "one")
		x = mustCreateCat(t, a, "X", "two")
		m1 = mustCreateCat(t, a, "M1", "one")
	})

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Order(s1, []string{x, m1}); err != nil {
			t.Fatalf("Order: %v", err)
		}
	})

	b := boardOf(t, dir)
	if got := catNameOf(b, b.Tasks[x]); got != "one" {
		t.Errorf("X category = %q, want one", got)
	}
	if got := catNameOf(b, b.Tasks[m1]); got != "one" {
		t.Errorf("M1 category = %q, want one", got)
	}
	var inOne []string
	for _, r := range b.Roots {
		if r.CatToWrite() == b.Tasks[s1].CatToWrite() {
			inOne = append(inOne, r.ID)
		}
	}
	if want := []string{s1, x, m1}; !slices.Equal(inOne, want) {
		t.Errorf("roots in one = %v, want %v", inOne, want)
	}
}

// A subtask can carry a stray category label (one clone sets the category
// while another moves the story under a parent). Ordered out to the root
// beside a story of that same category, it keeps the label.
func TestOrderStrayCategorySubtaskToRootKeepsItsCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var catID, anchor, child string
	withApp(t, dir, func(a *app.App) {
		catID = newCat(t, a, "features")
		anchor = mustCreateCat(t, a, "Anchor", "features")
		parent := mustCreate(t, a, "Parent", "")
		child = mustCreate(t, a, "Child", parent)
	})
	setRawLabels(t, dir, child, []string{task.CatPrefix + catID}, nil)

	withApp(t, dir, func(a *app.App) {
		if got := a.Board().Tasks[child].Cat; got != catID {
			t.Fatalf("test setup: child's category = %q, want the stray %q", got, catID)
		}
		if _, err := a.Order(anchor, []string{child}); err != nil {
			t.Fatalf("Order: %v", err)
		}
	})

	b := boardOf(t, dir)
	c := b.Tasks[child]
	if c.ParentID != "" || c.Cat != catID {
		t.Errorf("ParentID = %q, Cat = %q; want a root in %q", c.ParentID, c.Cat, catID)
	}
	var inCat []string
	for _, r := range b.Roots {
		if r.CatToWrite() == c.CatToWrite() {
			inCat = append(inCat, r.ID)
		}
	}
	if want := []string{anchor, child}; !slices.Equal(inCat, want) {
		t.Errorf("roots in features = %v, want %v", inCat, want)
	}
}
