package app_test

import (
	"errors"
	"math/rand"
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// Alias allocation is random, which would make a created task's ref untestable
// if the randomness were a package global. OpenWithRand is the seam: the same
// seed has to produce the same aliases, in the same order, every run.
func TestOpenWithRandMakesAliasesReproducible(t *testing.T) {
	t.Parallel()

	first := aliasesWithSeed(t, 7)
	second := aliasesWithSeed(t, 7)

	if len(first) != 3 {
		t.Fatalf("aliases = %v, want 3", first)
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("aliases %v and %v differ at %d, want the same seed to repeat", first, second, i)
		}
		if !task.IsAlias(first[i]) {
			t.Errorf("%q is not an alias", first[i])
		}
	}
	if first[0] == first[1] || first[1] == first[2] || first[0] == first[2] {
		t.Errorf("aliases %v are not all distinct", first)
	}
}

// A category groups stories. A child is already grouped — by its parent — so
// asking for both is a mistake worth naming rather than quietly ignoring.
func TestCreateRefusesACategoryOnAChild(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("OpenWithRand: %v", err)
	}
	defer closeApp(t, a)

	if _, err := a.NewCategory("Backend"); err != nil {
		t.Fatalf("NewCategory: %v", err)
	}
	story, err := a.Create("Build authentication", "", "", "backend")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// One that does not exist is refused the same: no category would do.
	for _, cat := range []string{"backend", "nope"} {
		if _, err := a.Create("Design login flow", story.Task.ID, "", cat); !errors.Is(err, app.ErrCategoryOnChild) {
			t.Fatalf("Create with the category %s on a child: err = %v, want ErrCategoryOnChild", cat, err)
		}
	}
	if n := len(a.Board().Tasks); n != 1 {
		t.Errorf("the board holds %d tasks, want only the story", n)
	}
}

// A title is a label-free field, but it still reaches the screen as a row and
// git-bug as a one-line string, so tasker judges it before it writes: the
// refusal has to be tasker's own words naming the title, not git-bug's
// "title has unsafe characters" reported from underneath a failed write.
func TestCreateRefusesAnUnusableTitle(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		title string
		want  error
	}{
		"empty":             {"   ", app.ErrEmptyTitle},
		"newline":           {"Build\nauthentication", app.ErrMultilineTitle},
		"carriage return":   {"Build\rauthentication", app.ErrMultilineTitle},
		"tab":               {"Build\tauthentication", app.ErrUnsafeTitle},
		"control character": {"Build \x1b[31mauthentication", app.ErrUnsafeTitle},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)

			a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
			if err != nil {
				t.Fatalf("OpenWithRand: %v", err)
			}
			defer closeApp(t, a)

			if _, err := a.Create(c.title, "", "", ""); !errors.Is(err, c.want) {
				t.Fatalf("Create(%q): err = %v, want %v", c.title, err, c.want)
			}
			if n := len(a.Board().Tasks); n != 0 {
				t.Errorf("the board holds %d tasks, want none written", n)
			}
		})
	}
}

// Private-use glyphs (Nerd Font, powerline) are printable in practice and
// git-bug accepts them, so a title may carry one.
func TestCreateAcceptsPrivateUseGlyphInATitle(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("OpenWithRand: %v", err)
	}
	defer closeApp(t, a)

	created, err := a.Create("on \ue0a0 main", "", "", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Task.Title != "on \ue0a0 main" {
		t.Errorf("Title = %q", created.Task.Title)
	}
}

// A description is written across lines on purpose, so newlines and tabs are
// what it is made of; every other control character is refused in tasker's
// own words, before the write, the way a title's is.
func TestCreateJudgesTheDescriptionBeforeItWrites(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		desc string
		want error
	}{
		"several lines":   {"JWT, RS256.\n\nKeys from the vault.", nil},
		"tabs":            {"JWT:\tRS256", nil},
		"windows endings": {"JWT, RS256.\r\nKeys from the vault.", nil},
		"escape sequence": {"JWT, \x1b[31mRS256", app.ErrUnsafeDescription},
		"bell":            {"JWT, RS256.\a", app.ErrUnsafeDescription},
		"private-use":     {"~/tasker on \ue0a0 main", nil},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)

			a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
			if err != nil {
				t.Fatalf("OpenWithRand: %v", err)
			}
			defer closeApp(t, a)

			created, err := a.Create("Build authentication", "", c.desc, "")
			if c.want == nil {
				if err != nil {
					t.Fatalf("Create with --desc %q: %v", c.desc, err)
				}
				if created.Task.Description != c.desc {
					t.Errorf("Description = %q, want %q", created.Task.Description, c.desc)
				}
				return
			}
			if !errors.Is(err, c.want) {
				t.Fatalf("Create with --desc %q: err = %v, want %v", c.desc, err, c.want)
			}
			if n := len(a.Board().Tasks); n != 0 {
				t.Errorf("the board holds %d tasks, want none written", n)
			}
		})
	}
}

// aliasesWithSeed creates three tasks in a fresh repository, with alias
// allocation drawing from the given seed, and returns the aliases they got.
func aliasesWithSeed(t *testing.T, seed int64) []string {
	t.Helper()

	dir := testrepo.New(t)

	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(seed)))
	if err != nil {
		t.Fatalf("OpenWithRand: %v", err)
	}
	defer closeApp(t, a)

	var out []string
	for _, title := range []string{"One", "Two", "Three"} {
		c, err := a.Create(title, "", "", "")
		if err != nil {
			t.Fatalf("Create(%q): %v", title, err)
		}
		if c.ReclaimedFrom != nil {
			t.Fatalf("Create(%q) reclaimed an alias in an empty repository", title)
		}
		out = append(out, c.Task.Alias)
	}
	return out
}

// i5: tasks nest without a depth limit.
func TestCreateFourthLevel(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, _, subtask, _ := seedTree(t, dir)

	var deep string
	withApp(t, dir, func(a *app.App) {
		deep = mustCreate(t, a, "Pick a key size", subtask)
	})

	if got := boardOf(t, dir).Depth(deep); got != 4 {
		t.Errorf("Depth = %d, want 4", got)
	}
}

// A new task lands after a sibling written without an order key too: the
// create gives that sibling its key first.
func TestCreateLandsAfterAKeylessSibling(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var story, keyed, added, root string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Story", "")
		keyed = mustCreate(t, a, "Keyed", story)
	})
	keyless := createRaw(t, dir, "Keyless", task.ParentPrefix+story)
	keylessRoot := createRaw(t, dir, "Keyless root")
	withApp(t, dir, func(a *app.App) {
		added = mustCreate(t, a, "Added", story)
		root = mustCreate(t, a, "Added root", "")
	})

	ids := func(ts []*task.Task) (out []string) {
		for _, x := range ts {
			out = append(out, x.ID)
		}
		return out
	}
	b := boardOf(t, dir)
	if got, want := ids(b.Children[story]), []string{keyed, keyless, added}; !slices.Equal(got, want) {
		t.Errorf("children = %v, want %v", got, want)
	}
	if got, want := ids(b.Roots), []string{story, keylessRoot, root}; !slices.Equal(got, want) {
		t.Errorf("roots = %v, want %v", got, want)
	}
}

// a3: adding open work beneath a closed task reopens the chain above it, the
// same way picking a finished task back up does.
func TestAddUnderClosedParentReopensTheChain(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)
	setStatus(t, dir, story, task.StatusDone, true)

	var added string
	withApp(t, dir, func(a *app.App) { added = mustCreate(t, a, "Audit", parent) })

	b := boardOf(t, dir)
	if got := b.Tasks[added].Status; got != task.StatusPending {
		t.Errorf("new task = %v, want pending", got)
	}
	for _, id := range []string{parent, story} {
		if got := b.Tasks[id].Status; got != task.StatusInProgress {
			t.Errorf("task %s = %v, want in-progress", id, got)
		}
	}
	for _, id := range []string{first, second} {
		if got := b.Tasks[id].Status; got != task.StatusDone {
			t.Errorf("sibling %s = %v, want it left done", id, got)
		}
	}
}

func TestAddUnderClosedParentStopsAtFirstOpenAncestor(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var story, branch string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Build authentication", "")
		mustCreate(t, a, "Write the docs", story)
		branch = mustCreate(t, a, "Implement JWT tokens", story)
		mustCreate(t, a, "RS256 signing", branch)
	})
	setStatus(t, dir, branch, task.StatusDone, true)

	withApp(t, dir, func(a *app.App) { mustCreate(t, a, "Key rotation", branch) })

	b := boardOf(t, dir)
	if got := b.Tasks[branch].Status; got != task.StatusInProgress {
		t.Errorf("branch = %v, want in-progress", got)
	}
	if got := b.Tasks[story].Status; got != task.StatusPending {
		t.Errorf("story = %v, want it left pending", got)
	}
}

func TestAddUnderOpenParentLeavesItAlone(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, parent, _, _ := seedTree(t, dir)
	before := operationCount(t, dir, parent)

	withApp(t, dir, func(a *app.App) { mustCreate(t, a, "Audit", parent) })

	if after := operationCount(t, dir, parent); after != before {
		t.Errorf("parent operations = %d, want %d: nothing to write", after, before)
	}
	if got := boardOf(t, dir).Tasks[parent].Status; got != task.StatusPending {
		t.Errorf("parent = %v, want pending", got)
	}
}
