package app_test

import (
	"errors"
	"math/rand"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// Alias allocation is random, which would make a created task's ref untestable
// if the randomness were a package global. OpenWithRand is the seam: the same
// seed has to produce the same aliases, in the same order, every run.
func TestOpenWithRandMakesAliasesReproducible(t *testing.T) {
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
	dir := testrepo.New(t)

	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("OpenWithRand: %v", err)
	}
	defer closeApp(t, a)

	story, err := a.Create("Build authentication", "", "", "backend")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if _, err := a.Create("Design login flow", story.Task.ID, "", "backend"); !errors.Is(err, app.ErrCategoryOnChild) {
		t.Fatalf("Create with a category on a child: err = %v, want ErrCategoryOnChild", err)
	}
	if n := len(a.Board().Tasks); n != 1 {
		t.Errorf("the board holds %d tasks, want only the story", n)
	}
}

// A category is written as a "t:cat:" label and printed as a group header, so
// it has to be one line of printable text outside tasker's own namespace.
// git-bug would refuse the unsafe label too, but only after the write was
// attempted and in its own wording; these are tasker's refusals, before it.
func TestCreateRefusesAnInvalidCategory(t *testing.T) {
	cases := map[string]struct {
		cat  string
		want error
	}{
		"control character": {"back\x1b[31mend", app.ErrUnsafeCategory},
		"newline":           {"back\nend", app.ErrUnsafeCategory},
		"reserved prefix":   {"t:status:done", app.ErrReservedCategory},
		"reserved alone":    {"t:", app.ErrReservedCategory},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)

			a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
			if err != nil {
				t.Fatalf("OpenWithRand: %v", err)
			}
			defer closeApp(t, a)

			if _, err := a.Create("Build authentication", "", "", c.cat); !errors.Is(err, c.want) {
				t.Fatalf("Create with --cat %q: err = %v, want %v", c.cat, err, c.want)
			}
			if n := len(a.Board().Tasks); n != 0 {
				t.Errorf("the board holds %d tasks, want none written", n)
			}
		})
	}
}

// A title is a label-free field, but it still reaches the screen as a row and
// git-bug as a one-line string, so tasker judges it before it writes: the
// refusal has to be tasker's own words naming the title, not git-bug's
// "title has unsafe characters" reported from underneath a failed write.
func TestCreateRefusesAnUnusableTitle(t *testing.T) {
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

// A description is written across lines on purpose, so newlines and tabs are
// what it is made of; every other control character is refused in tasker's
// own words, before the write, the way a title's is.
func TestCreateJudgesTheDescriptionBeforeItWrites(t *testing.T) {
	cases := map[string]struct {
		desc string
		want error
	}{
		"several lines":   {"JWT, RS256.\n\nKeys from the vault.", nil},
		"tabs":            {"JWT:\tRS256", nil},
		"windows endings": {"JWT, RS256.\r\nKeys from the vault.", nil},
		"escape sequence": {"JWT, \x1b[31mRS256", app.ErrUnsafeDescription},
		"bell":            {"JWT, RS256.\a", app.ErrUnsafeDescription},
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

// A category on a child is refused for where it was given, whatever it says,
// and SetCategory judges placement first for the same reason: a flag that
// does not belong on this task is not improved by a better value. The two
// orders have to agree, or the same mistake reads two ways.
func TestCategoryPlacementIsJudgedBeforeTheValue(t *testing.T) {
	dir := testrepo.New(t)

	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("OpenWithRand: %v", err)
	}
	defer closeApp(t, a)

	story, err := a.Create("Build authentication", "", "", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	child, err := a.Create("Design login flow", story.Task.ID, "", "")
	if err != nil {
		t.Fatalf("Create child: %v", err)
	}

	if _, err := a.Create("Implement JWT", story.Task.ID, "", "t:status:done"); !errors.Is(err, app.ErrCategoryOnChild) {
		t.Errorf("Create with a reserved category on a child: err = %v, want ErrCategoryOnChild", err)
	}
	if _, err := a.SetCategory(child.Task.ID, "t:status:done"); !errors.Is(err, app.ErrNotRoot) {
		t.Errorf("SetCategory with a reserved category on a child: err = %v, want ErrNotRoot", err)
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
