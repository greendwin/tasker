package render_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

func idsOfSet(s map[string]bool) []string {
	var out []string
	for id, ok := range s {
		if ok {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func wantSet(t *testing.T, got map[string]bool, want ...string) {
	t.Helper()
	slices.Sort(want)
	if g := idsOfSet(got); !slices.Equal(g, want) {
		t.Errorf("set = %v, want %v", g, want)
	}
}

func TestReviewSetHoldsReviewTasksAndAncestors(t *testing.T) {
	wantSet(t, render.ReviewSet(fixtureBoard(t)), idAE2, idAD7, idAB1)
}

func TestSubtreeSetHidesClosedDescendantsUnlessAll(t *testing.T) {
	b := fixtureBoard(t)
	wantSet(t, render.SubtreeSet(b, []*task.Task{b.Tasks[idAB1]}, false), idAB1, idAD7, idAE2)
	wantSet(t, render.SubtreeSet(b, []*task.Task{b.Tasks[idBH2]}, false), idBH2)
	wantSet(t, render.SubtreeSet(b, []*task.Task{b.Tasks[idBH2]}, true), idBH2, idCF1, idCG8)
}

// Review Focus 2: a named closed task is drawn, with its ancestors.
func TestSubtreeSetKeepsANamedClosedTask(t *testing.T) {
	b := fixtureBoard(t)
	wantSet(t, render.SubtreeSet(b, []*task.Task{b.Tasks[idCF1]}, false), idCF1, idBH2)
}

func TestSubsetDrawsOnlyTheSet(t *testing.T) {
	b := fixtureBoard(t)
	out := stripANSI(render.Subset(b, render.ReviewSet(b), render.Every, false, render.Options{}))
	for _, want := range []string{"Build authentication", "Implement JWT tokens", "RS256 signing"} {
		if !contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"Rate limiting", "(uncategorized)"} {
		if contains(out, not) {
			t.Errorf("has %q:\n%s", not, out)
		}
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
