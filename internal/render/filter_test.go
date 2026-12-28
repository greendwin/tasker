package render_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// matchBoard: backend holds s1 > d1 (done), t1 > k1; tooling holds s2.
func matchBoard(t *testing.T) *task.Board {
	return board(t,
		taskSpec{id: idS1, alias: "s1", title: "Story one", ord: "a", cat: "backend", status: task.StatusInProgress},
		taskSpec{id: idD1, alias: "d1", title: "Done one", parent: idS1, ord: "a", status: task.StatusDone},
		taskSpec{id: idT1, alias: "t1", title: "Task", parent: idS1, ord: "b", status: task.StatusInProgress},
		taskSpec{id: idK1, alias: "k1", title: "Kid", parent: idT1, ord: "a", status: task.StatusPending},
		taskSpec{id: idS2, alias: "s2", title: "Story two", ord: "b", cat: "tooling", status: task.StatusPending},
	)
}

func matchID(id string) func(*task.Task) bool {
	return func(t *task.Task) bool { return t.ID == id }
}

func lineIDs(ls []render.Line) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.TaskID
	}
	return out
}

func TestLinesMatchDrawsAncestorsDimmed(t *testing.T) {
	t.Parallel()
	b := matchBoard(t)
	v := render.Visibility{TUI: true, Match: matchID(idK1)}
	plain := render.Lines(b, v, render.Options{})
	if got, want := lineIDs(plain), []string{"", idS1, idT1, idK1}; !slices.Equal(got, want) {
		t.Fatalf("lines %q, want %q", got, want)
	}
	colored := render.Lines(b, v, render.Options{Color: true})
	for i, l := range colored {
		wantDim := l.TaskID == idS1 || l.TaskID == idT1
		if l.Dim != wantDim || plain[i].Dim != wantDim {
			t.Errorf("%q: Dim = %t, %t in colour, want %t", plain[i].Text, plain[i].Dim, l.Dim, wantDim)
		}
		if dimmed := render.NewStyles(true).Count(plain[i].Text); (l.Text == dimmed) != wantDim {
			t.Errorf("row %q drawn as %q", plain[i].Text, l.Text)
		}
	}
}

func TestLinesMatchOpensFolds(t *testing.T) {
	t.Parallel()
	b := matchBoard(t)
	folded := map[string]bool{b.Categories[0].ID: true}
	ls := render.Lines(b, render.Visibility{TUI: true, Folded: folded, Match: matchID(idK1)}, render.Options{})
	if _, ok := lineOf(ls, idK1); !ok || !strings.HasPrefix(ls[0].Text, "▾ backend") {
		t.Errorf("lines %q", lineTexts(ls))
	}
}

func TestLinesMatchStaysWithinTheView(t *testing.T) {
	t.Parallel()
	b := matchBoard(t)
	for _, c := range []struct {
		name string
		v    render.Visibility
		want bool
	}{
		{"open", render.Visibility{}, false},
		{"shown", render.Visibility{Shown: map[string]bool{idS1: true}}, true},
		{"kept", render.Visibility{Kept: map[string]bool{idD1: true}}, true},
		{"all", render.Visibility{All: true}, true},
	} {
		c.v.Match = matchID(idD1)
		ls := render.Lines(b, c.v, render.Options{})
		if _, ok := lineOf(ls, idD1); ok != c.want {
			t.Errorf("%s: drawn %t, want %t: %q", c.name, ok, c.want, lineTexts(ls))
		}
	}
}

func TestLinesMatchNothing(t *testing.T) {
	t.Parallel()
	ls := render.Lines(matchBoard(t), render.Visibility{TUI: true, Match: matchID("none")}, render.Options{})
	if len(ls) != 0 {
		t.Errorf("lines %q", lineTexts(ls))
	}
}

func TestMatches(t *testing.T) {
	t.Parallel()
	b := matchBoard(t)
	match := func(t *task.Task) bool { return t.ID == idD1 || t.ID == idK1 }
	for name, c := range map[string]struct {
		v    render.Visibility
		want []string
	}{
		"closed hidden":  {render.Visibility{Match: match}, []string{idK1}},
		"all":            {render.Visibility{Match: match, All: true}, []string{idD1, idK1}},
		"kept":           {render.Visibility{Match: match, Kept: map[string]bool{idD1: true}}, []string{idD1, idK1}},
		"folds are open": {render.Visibility{Match: match, Folded: map[string]bool{"backend": true}}, []string{idK1}},
	} {
		var got []string
		for _, tk := range render.Matches(b, c.v) {
			got = append(got, tk.ID)
		}
		slices.Sort(got)
		slices.Sort(c.want)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
