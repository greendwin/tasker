package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// createRaw writes a bug with exactly the given labels, bypassing the app,
// the way a legacy or hand-edited board comes to exist.
func createRaw(t *testing.T, dir, title string, labels ...string) string {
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

	id, err := r.Create(title, "", labels)
	if err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
	return id
}

func opCount(t *testing.T, dir, id string) int {
	t.Helper()

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("gitbug.Open: %v", err)
	}
	defer func() { _ = r.Close() }()

	n, err := r.OperationCount(id)
	if err != nil {
		t.Fatalf("OperationCount: %v", err)
	}
	return n
}

// createDuplicates makes two categories of one name, and tells the one a heal
// keeps: the older, or the lower id when both are of the same second.
func createDuplicates(t *testing.T, dir string) (winner, loser string) {
	t.Helper()
	x := createRaw(t, dir, "Features", task.KindPrefix+task.KindCategory)
	y := createRaw(t, dir, "features", task.KindPrefix+task.KindCategory)

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("gitbug.Open: %v", err)
	}
	defer func() { _ = r.Close() }()
	created := map[string]time.Time{}
	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatalf("Snapshots: %v", err)
	}
	for _, s := range snaps {
		created[s.ID] = s.CreatedAt
	}
	if created[y].Before(created[x]) || created[y].Equal(created[x]) && y < x {
		return y, x
	}
	return x, y
}

func categoryNames(cs []*task.Category) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

func TestHealConvertsLegacySlugs(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s1 := createRaw(t, dir, "One", task.OrdPrefix+"a", task.CatPrefix+"backend")
	s2 := createRaw(t, dir, "Two", task.OrdPrefix+"b", task.CatPrefix+"backend")
	s3 := createRaw(t, dir, "Three", task.OrdPrefix+"c", task.CatPrefix+"api")

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Heal(); err != nil {
			t.Fatalf("Heal: %v", err)
		}
		b := a.Board()
		if got := categoryNames(b.Categories); !slices.Equal(got, []string{"api", "backend"}) {
			t.Fatalf("categories = %v, want [api backend]", got)
		}
		if len(b.Conversions) != 0 {
			t.Errorf("Conversions after Heal = %v", b.Conversions)
		}
		for _, c := range b.Categories {
			if c.Legacy {
				t.Errorf("category %q still legacy", c.Name)
			}
		}
		api, backend := b.Categories[0].ID, b.Categories[1].ID
		for id, want := range map[string]string{s1: backend, s2: backend, s3: api} {
			if got := b.Tasks[id].Cat; got != want {
				t.Errorf("story %s Cat = %q, want %q", id, got, want)
			}
		}
	})

	before := opCount(t, dir, s1)
	withApp(t, dir, func(a *app.App) {
		repairs, err := a.Heal()
		if err != nil || repairs != nil {
			t.Fatalf("second Heal = %v, %v; want nil, nil", repairs, err)
		}
	})
	if got := opCount(t, dir, s1); got != before {
		t.Errorf("second Heal wrote: ops %d -> %d", before, got)
	}
}

// assertConvergedOnto heals dir once and checks every story ends up in the
// single category catID, then that a second Heal writes nothing.
func assertConvergedOnto(t *testing.T, dir, catID string, stories ...string) {
	t.Helper()

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Heal(); err != nil {
			t.Fatalf("Heal: %v", err)
		}
		b := a.Board()
		if got := categoryNames(b.Categories); !slices.Equal(got, []string{"backend"}) {
			t.Errorf("categories = %v, want [backend]", got)
		}
		if len(b.Conversions) != 0 {
			t.Errorf("Conversions after Heal = %v", b.Conversions)
		}
		for _, id := range stories {
			if got := b.Tasks[id].Cat; got != catID {
				t.Errorf("story %s Cat = %q, want %q", id, got, catID)
			}
		}
	})
	withApp(t, dir, func(a *app.App) {
		repairs, err := a.Heal()
		if err != nil || repairs != nil {
			t.Fatalf("second Heal = %v, %v; want nil, nil", repairs, err)
		}
	})
}

// A conversion that crashed right after creating the category bug: the next
// Heal reuses that bug rather than creating a second one.
func TestHealFinishesConversionInterruptedAfterCreate(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s1 := createRaw(t, dir, "One", task.OrdPrefix+"a", task.CatPrefix+"backend")
	s2 := createRaw(t, dir, "Two", task.OrdPrefix+"b", task.CatPrefix+"backend")
	cat := createRaw(t, dir, "backend", task.KindPrefix+task.KindCategory, task.OrdPrefix+"a")

	assertConvergedOnto(t, dir, cat, s1, s2)
}

// A conversion that crashed after repointing some stories: the rest join
// the same category.
func TestHealFinishesConversionInterruptedMidRepoint(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	cat := createRaw(t, dir, "backend", task.KindPrefix+task.KindCategory, task.OrdPrefix+"a")
	s1 := createRaw(t, dir, "One", task.OrdPrefix+"a", task.CatPrefix+cat)
	s2 := createRaw(t, dir, "Two", task.OrdPrefix+"b", task.CatPrefix+"backend")

	assertConvergedOnto(t, dir, cat, s1, s2)
}

func TestHealConvertsCaseVariantSlugsToOneCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s1 := createRaw(t, dir, "One", task.OrdPrefix+"a", task.CatPrefix+"bugs")
	s2 := createRaw(t, dir, "Two", task.OrdPrefix+"b", task.CatPrefix+"Bugs")

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Heal(); err != nil {
			t.Fatalf("Heal: %v", err)
		}
		b := a.Board()
		// Named the way it was first written: the earliest story's spelling,
		// ties (same-second creation) to the lower id.
		want := "bugs"
		if t1, t2 := b.Tasks[s1], b.Tasks[s2]; t2.CreatedAt.Before(t1.CreatedAt) ||
			(t2.CreatedAt.Equal(t1.CreatedAt) && s2 < s1) {
			want = "Bugs"
		}
		if got := categoryNames(b.Categories); !slices.Equal(got, []string{want}) {
			t.Fatalf("categories = %v, want [%s]", got, want)
		}
		// A second category bug would only show as a pending merge.
		if len(b.Repairs) != 0 {
			t.Errorf("repairs after Heal = %+v, want none", b.Repairs)
		}
		cat := b.Categories[0].ID
		for _, id := range []string{s1, s2} {
			if got := b.Tasks[id].Cat; got != cat {
				t.Errorf("story %s Cat = %q, want %q", id, got, cat)
			}
		}
	})
	for _, id := range []string{s1, s2} {
		for _, l := range rawLabels(t, dir, id) {
			if l == task.CatPrefix+"bugs" || l == task.CatPrefix+"Bugs" {
				t.Errorf("story %s still carries %s", id, l)
			}
		}
	}
}

func TestHealDoesNotTouchUnknownCategoryReference(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	unknown := strings.Repeat("ab", 32)
	story := createRaw(t, dir, "Story", task.OrdPrefix+"m", task.CatPrefix+unknown, task.AliasPrefix+"s1")

	before := opCount(t, dir, story)
	withApp(t, dir, func(a *app.App) {
		if _, err := a.Heal(); err != nil {
			t.Fatalf("Heal: %v", err)
		}
	})
	if got := opCount(t, dir, story); got != before {
		t.Errorf("story ops %d -> %d, want unchanged", before, got)
	}
}

// One entity carrying several repairs is healed once and nothing is lost:
// the duplicate loser has a dropped t:ord: label and is closed.
func TestHealMergesSeveralRepairsForOneCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	winner, loser := createDuplicates(t, dir)
	setRawLabels(t, dir, winner, []string{task.OrdPrefix + "a"}, nil)
	setRawLabels(t, dir, loser, []string{task.OrdPrefix + "b"}, nil)
	setRawLabels(t, dir, loser, []string{task.OrdPrefix + "c"}, nil)
	story := createRaw(t, dir, "Story", task.OrdPrefix+"m", task.CatPrefix+loser, task.AliasPrefix+"s1")
	ops := func() [3]int { return [3]int{opCount(t, dir, winner), opCount(t, dir, loser), opCount(t, dir, story)} }
	before := ops()

	withApp(t, dir, func(a *app.App) {
		var forLoser int
		for _, r := range a.Board().Repairs {
			if r.TaskID == loser {
				forLoser++
			}
		}
		if forLoser < 2 {
			t.Fatalf("setup: %d repairs for the loser, want at least 2: %+v", forLoser, a.Board().Repairs)
		}
		if _, err := a.Heal(); err != nil {
			t.Fatalf("Heal: %v", err)
		}
		b := a.Board()
		if len(b.Repairs) != 0 {
			t.Errorf("repairs left after Heal: %v", b.Repairs)
		}
		if !b.ClosedCategories[loser] {
			t.Errorf("loser not closed")
		}
		if b.CategoryByID[winner] == nil || len(b.Categories) != 1 {
			t.Errorf("categories = %v, want only the winner", categoryNames(b.Categories))
		}
		if got := b.Tasks[story].Cat; got != winner {
			t.Errorf("story Cat = %q, want winner %q", got, winner)
		}
	})

	if n := strings.Count(strings.Join(rawLabels(t, dir, loser), " "), task.OrdPrefix); n > 1 {
		t.Errorf("loser still has %d ord labels", n)
	}

	withApp(t, dir, func(a *app.App) {
		if repairs, err := a.Heal(); err != nil || repairs != nil {
			t.Errorf("second Heal = %v, %v; want nil, nil", repairs, err)
		}
	})
	// The story and the loser's labels take one operation each; closing the
	// loser is another.
	want := [3]int{before[0], before[1] + 2, before[2] + 1}
	if got := ops(); got != want {
		t.Errorf("operations of winner, loser and story = %v, want %v", got, want)
	}
}

func TestNewCategoryOrderedLast(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		for _, n := range []string{"First", "Second", " Third "} {
			if _, err := a.NewCategory(n); err != nil {
				t.Fatalf("NewCategory(%q): %v", n, err)
			}
		}
		if got := categoryNames(a.Board().Categories); !slices.Equal(got, []string{"First", "Second", "Third"}) {
			t.Errorf("categories = %v", got)
		}
	})
}

func TestNewCategoryRefusesDuplicateIgnoringCase(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		if _, err := a.NewCategory("Features"); err != nil {
			t.Fatal(err)
		}
		_, err := a.NewCategory("features")
		var dup *app.DuplicateCategoryError
		if !errors.As(err, &dup) {
			t.Fatalf("err = %v, want *DuplicateCategoryError", err)
		}
		if want := `tasker: a category named "Features" already exists`; err.Error() != want {
			t.Errorf("message = %q, want %q", err.Error(), want)
		}
	})
}

func TestNewCategoryRefusesEmptyAndMultiline(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		if _, err := a.NewCategory("  "); !errors.Is(err, app.ErrEmptyCategoryName) {
			t.Errorf("empty: err = %v", err)
		}
		if _, err := a.NewCategory("a\nb"); !errors.Is(err, app.ErrUnsafeCategoryName) {
			t.Errorf("multiline: err = %v", err)
		}
	})
}

func TestRenameCategoryKeepsStories(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var catID, story string
	withApp(t, dir, func(a *app.App) {
		c, err := a.NewCategory("Features")
		if err != nil {
			t.Fatal(err)
		}
		catID = c.ID
	})
	story = createRaw(t, dir, "Story", task.OrdPrefix+"m", task.CatPrefix+catID, task.AliasPrefix+"s1")
	before := opCount(t, dir, story)

	withApp(t, dir, func(a *app.App) {
		changed, err := a.RenameCategory("feat", "FEATURES")
		if err != nil || !changed {
			t.Fatalf("case-only rename = %v, %v", changed, err)
		}
		changed, err = a.RenameCategory(catID, "FEATURES")
		if err != nil || changed {
			t.Fatalf("same-name rename = %v, %v; want unchanged", changed, err)
		}
		changed, err = a.RenameCategory(catID, "Work")
		if err != nil || !changed {
			t.Fatalf("rename = %v, %v", changed, err)
		}
		c := a.Board().CategoryByID[catID]
		if c == nil || c.Name != "Work" {
			t.Fatalf("category = %+v", c)
		}
		if got := a.Board().Tasks[story].CatID; got != catID {
			t.Errorf("story CatID = %q, want %q", got, catID)
		}
		if _, err := a.NewCategory("Other"); err != nil {
			t.Fatal(err)
		}
		if _, err := a.RenameCategory(catID, "other"); err == nil {
			t.Errorf("rename onto another category's name succeeded")
		}
	})
	if got := opCount(t, dir, story); got != before {
		t.Errorf("story ops %d -> %d", before, got)
	}
}

func TestRemoveCategoryRefusesClosedStories(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var catID string
	withApp(t, dir, func(a *app.App) {
		c, err := a.NewCategory("Features")
		if err != nil {
			t.Fatal(err)
		}
		catID = c.ID
	})
	story := createRaw(t, dir, "Closed story", task.OrdPrefix+"m", task.CatPrefix+catID)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetClosed(story, true); err != nil {
		t.Fatal(err)
	}
	_ = r.Close()

	withApp(t, dir, func(a *app.App) {
		err := a.RemoveCategory("Features")
		var inUse *app.CategoryInUseError
		if !errors.As(err, &inUse) {
			t.Fatalf("err = %v, want *CategoryInUseError", err)
		}
		if len(inUse.Stories) != 1 || !strings.Contains(err.Error(), "still has 1 story") {
			t.Errorf("stories = %d, message %q", len(inUse.Stories), err)
		}
	})
}

func TestCategoryInUseErrorPlural(t *testing.T) {
	t.Parallel()

	err := &app.CategoryInUseError{
		Category: &task.Category{Name: "X"},
		Stories:  []*task.Task{{}, {}},
	}
	if !strings.Contains(err.Error(), "still has 2 stories (move them first") {
		t.Errorf("message = %q", err)
	}
}

func TestRemoveEmptyCategoryClosesIt(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		c, err := a.NewCategory("Features")
		if err != nil {
			t.Fatal(err)
		}
		if err := a.RemoveCategory("Features"); err != nil {
			t.Fatal(err)
		}
		b := a.Board()
		if b.CategoryByID[c.ID] != nil || len(b.Categories) != 0 {
			t.Errorf("category still live: %v", categoryNames(b.Categories))
		}
		if !b.ClosedCategories[c.ID] {
			t.Errorf("category not in ClosedCategories")
		}
	})
}

func TestOrderCategories(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		for _, n := range []string{"A", "B", "C"} {
			if _, err := a.NewCategory(n); err != nil {
				t.Fatal(err)
			}
		}
		written, err := a.OrderCategories("C", []string{"A"})
		if err != nil {
			t.Fatal(err)
		}
		if len(written) != 1 || written[0].Name != "A" {
			t.Errorf("written = %v, want [A]", categoryNames(written))
		}
		if got := categoryNames(a.Board().Categories); !slices.Equal(got, []string{"B", "C", "A"}) {
			t.Fatalf("after OrderCategories = %v, want [B C A]", got)
		}

		if written, err := a.OrderCategories("C", []string{"A"}); err != nil || written != nil {
			t.Errorf("repeat = %v, %v; want nil, nil", written, err)
		}

		if _, err := a.OrderCategoriesFront([]string{"C"}); err != nil {
			t.Fatal(err)
		}
		if got := categoryNames(a.Board().Categories); !slices.Equal(got, []string{"C", "B", "A"}) {
			t.Errorf("after OrderCategoriesFront = %v, want [C B A]", got)
		}

		_, err = a.OrderCategories("B", []string{"A", "B"})
		if !errors.Is(err, app.ErrCategoryAnchorIsMoving) || !strings.Contains(err.Error(), `"B"`) {
			t.Errorf("anchor in refs: err = %v", err)
		}
	})
}

// Only the category that moves is written, and once.
func TestOrderCategoriesWritesOnlyTheMoved(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var ids []string
	withApp(t, dir, func(a *app.App) { ids = []string{newCat(t, a, "A"), newCat(t, a, "B"), newCat(t, a, "C")} })
	ops := func() []int { return []int{opCount(t, dir, ids[0]), opCount(t, dir, ids[1]), opCount(t, dir, ids[2])} }

	want := ops()
	want[0]++
	withApp(t, dir, func(a *app.App) {
		if _, err := a.OrderCategories("C", []string{"A"}); err != nil {
			t.Fatal(err)
		}
	})
	if got := ops(); !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// catNameOf is the name of the live category task t is drawn under, or "".
func catNameOf(b *task.Board, t *task.Task) string {
	if c := b.CategoryByID[t.CatID]; c != nil {
		return c.Name
	}
	return ""
}

// A story carrying both ids of a duplicate pair keeps the winner's label:
// the repairs of one story must not remove a label another one adds.
func TestHealKeepsCategoryOfStoryCarryingBothDuplicateIds(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	winner, loser := createDuplicates(t, dir)
	setRawLabels(t, dir, winner, []string{task.OrdPrefix + "a"}, nil)
	setRawLabels(t, dir, loser, []string{task.OrdPrefix + "b"}, nil)
	story := createRaw(t, dir, "Story", task.OrdPrefix+"m", task.CatPrefix+winner)
	setRawLabels(t, dir, story, []string{task.CatPrefix + loser}, nil)

	assertStoryInWinner(t, dir, story, winner)
}

// The same story carrying the legacy slug plus the converted id.
func TestHealKeepsCategoryOfStoryCarryingSlugAndId(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	live := createRaw(t, dir, "Features", task.KindPrefix+task.KindCategory, task.OrdPrefix+"a")
	story := createRaw(t, dir, "Story", task.OrdPrefix+"m", task.CatPrefix+live)
	setRawLabels(t, dir, story, []string{task.CatPrefix + "features"}, nil)

	assertStoryInWinner(t, dir, story, live)
}

func assertStoryInWinner(t *testing.T, dir, story, winner string) {
	t.Helper()
	withApp(t, dir, func(a *app.App) {
		if _, err := a.Heal(); err != nil {
			t.Fatalf("Heal: %v", err)
		}
		if got := a.Board().Tasks[story].CatID; got != winner {
			t.Errorf("CatID = %q, want %q", got, winner)
		}
	})
	var cats []string
	for _, l := range rawLabels(t, dir, story) {
		if strings.HasPrefix(l, task.CatPrefix) {
			cats = append(cats, l)
		}
	}
	if !slices.Equal(cats, []string{task.CatPrefix + winner}) {
		t.Errorf("cat labels = %v, want only the winner's", cats)
	}
	withApp(t, dir, func(a *app.App) {
		if repairs, err := a.Heal(); err != nil || repairs != nil {
			t.Errorf("second Heal = %v, %v; want nil, nil", repairs, err)
		}
	})
}

func TestOrderCategoriesJoinsWriteAndReloadErrors(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		for _, name := range []string{"One", "Two", "Three"} {
			if _, err := a.NewCategory(name); err != nil {
				t.Fatal(err)
			}
		}
		a.SetPlaceForTest(func(string, func() error) error { return errDiskFull })
		a.SetReloadForTest(func(func() error) error { return errUnreadable })

		_, err := a.OrderCategories("One", []string{"Three"})
		if !errors.Is(err, errDiskFull) || !errors.Is(err, app.ErrReadBack) || !errors.Is(err, errUnreadable) {
			t.Fatalf("err = %v, want %v joined with ErrReadBack wrapping %v", err, errDiskFull, errUnreadable)
		}
	})
}

func TestOrderCategoriesFrontOnTheFirstCategoryWritesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		for _, n := range []string{"First", "Second"} {
			newCat(t, a, n)
		}
	})
	var firstID string
	withApp(t, dir, func(a *app.App) { firstID = a.Board().Categories[0].ID })
	before := operationCount(t, dir, firstID)

	withApp(t, dir, func(a *app.App) {
		written, err := a.OrderCategoriesFront([]string{"First"})
		if err != nil {
			t.Fatalf("OrderCategoriesFront: %v", err)
		}
		if len(written) != 0 {
			t.Errorf("wrote %d categories, want none", len(written))
		}
	})
	if got := operationCount(t, dir, firstID); got != before {
		t.Errorf("First took %d operations, want 0", got-before)
	}
}
