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
