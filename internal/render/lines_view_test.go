package render_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

const (
	idS1 = "a51aaaa00000000000000000000000000000000s1"
	idD1 = "ad1aaaa00000000000000000000000000000000d1"
	idS2 = "b52bbbb00000000000000000000000000000000s2"
	idD2 = "bd2bbbb00000000000000000000000000000000d2"
	idT1 = "c71cccc00000000000000000000000000000000t1"
	idK1 = "c81cccc00000000000000000000000000000000k1"
	idO1 = "d01dddd00000000000000000000000000000000o1"
	idH1 = "d11dddd00000000000000000000000000000000h1"
)

func lineTexts(ls []render.Line) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.Text
	}
	return out
}

func lineOf(ls []render.Line, id string) (render.Line, bool) {
	for _, l := range ls {
		if l.TaskID == id {
			return l, true
		}
	}
	return render.Line{}, false
}

func TestLinesZeroViewIsList(t *testing.T) {
	b := linesBoard(t)
	for _, color := range []bool{false, true} {
		o := render.Options{Color: color}
		diffLines(t, joinLines(render.Lines(b, render.Visibility{}, o)), render.List(b, o))
	}
}

func TestLinesAllViewIsListAll(t *testing.T) {
	b := linesBoard(t)
	for _, color := range []bool{false, true} {
		o := render.Options{Color: color}
		diffLines(t, joinLines(render.Lines(b, render.Visibility{All: true}, o)), render.ListAll(b, o))
	}
}

func twoStoriesBoard(t *testing.T) *task.Board {
	return board(t,
		taskSpec{id: idS1, alias: "s1", title: "Story one", ord: "a", status: task.StatusInProgress},
		taskSpec{id: idD1, alias: "d1", title: "Done one", parent: idS1, ord: "a", status: task.StatusDone},
		taskSpec{id: idS2, alias: "s2", title: "Story two", ord: "b", status: task.StatusPending},
		taskSpec{id: idD2, alias: "d2", title: "Done two", parent: idS2, ord: "a", status: task.StatusDone},
	)
}

func TestLinesShownStoryRevealsOnlyItsClosed(t *testing.T) {
	b := twoStoriesBoard(t)
	ls := render.Lines(b, render.Visibility{Shown: map[string]bool{idS1: true}}, render.Options{})
	d1, ok := lineOf(ls, idD1)
	if !ok || !strings.Contains(d1.Text, "[x] Done one") {
		t.Fatalf("d1 not drawn as done: %q", lineTexts(ls))
	}
	if _, ok := lineOf(ls, idD2); ok {
		t.Errorf("d2 drawn though S2 is not shown: %q", lineTexts(ls))
	}
	s1, _ := lineOf(ls, idS1)
	if strings.Contains(s1.Text, "subtask") {
		t.Errorf("S1 still counts its shown subtasks: %q", s1.Text)
	}
	s2, _ := lineOf(ls, idS2)
	if !strings.Contains(s2.Text, "(+1 subtask)") {
		t.Errorf("S2 lost its count: %q", s2.Text)
	}
	for _, l := range ls {
		if strings.Contains(l.Text, "[ ]") {
			t.Errorf("pending marker without All: %q", l.Text)
		}
	}
}

func TestLinesKeptClosedDrawsWithAncestors(t *testing.T) {
	b := board(t,
		taskSpec{id: idS1, alias: "s1", title: "Story", ord: "a", status: task.StatusDone},
		taskSpec{id: idT1, alias: "t1", title: "Task", parent: idS1, ord: "a", status: task.StatusDone},
		taskSpec{id: idK1, alias: "k1", title: "Kept", parent: idT1, ord: "a", status: task.StatusDone},
	)
	got := render.Lines(b, render.Visibility{Kept: map[string]bool{idK1: true, "nope": true}}, render.Options{})
	want := render.Lines(b, render.Visibility{All: true}, render.Options{})
	if strings.Join(lineTexts(got), "\n") != strings.Join(lineTexts(want), "\n") {
		t.Fatalf("kept rows:\n%s\nwant:\n%s", strings.Join(lineTexts(got), "\n"), strings.Join(lineTexts(want), "\n"))
	}
	if len(got) != 3 || got[0].TaskID != idS1 || got[1].TaskID != idT1 || got[2].TaskID != idK1 {
		t.Errorf("order = %q", lineTexts(got))
	}
}

func TestLinesKeptDoesNotChangeCounts(t *testing.T) {
	b := board(t,
		taskSpec{id: idS1, alias: "p1", title: "Parent", ord: "a", status: task.StatusInProgress},
		taskSpec{id: idO1, alias: "o1", title: "Open", parent: idS1, ord: "a", status: task.StatusPending},
		taskSpec{id: idK1, alias: "k1", title: "Kept", parent: idS1, ord: "b", status: task.StatusDone},
		taskSpec{id: idH1, alias: "h1", title: "Hidden", parent: idS1, ord: "c", status: task.StatusDone},
	)
	ls := render.Lines(b, render.Visibility{Kept: map[string]bool{idK1: true}}, render.Options{})
	p, _ := lineOf(ls, idS1)
	if strings.Contains(p.Text, "subtask") {
		t.Errorf("parent row counts closed work: %q", p.Text)
	}
	if _, ok := lineOf(ls, idK1); !ok {
		t.Errorf("kept row not drawn: %q", lineTexts(ls))
	}
	if _, ok := lineOf(ls, idH1); ok {
		t.Errorf("unkept closed row drawn: %q", lineTexts(ls))
	}
}

func TestLinesTitleAt(t *testing.T) {
	b := linesBoard(t)
	for _, v := range []render.Visibility{{All: true}, {All: true, TUI: true, Folded: map[string]bool{}}} {
		for _, l := range render.Lines(b, v, render.Options{}) {
			want := ""
			switch {
			case l.TaskID != "":
				want = b.Tasks[l.TaskID].Title
			case l.Cat == "":
				want = "(uncategorized)"
			default:
				for _, c := range b.Categories {
					if c.ID == l.Cat {
						want = c.Name
					}
				}
			}
			rs := []rune(l.Text)
			if l.TitleAt > len(rs) || !strings.HasPrefix(string(rs[l.TitleAt:]), want) {
				t.Errorf("TitleAt %d in %q does not start %q", l.TitleAt, l.Text, want)
			}
		}
	}
}

func TestStoryOf(t *testing.T) {
	b := fixtureBoard(t)
	for id, want := range map[string]string{idAE2: idAB1, idAB1: idAB1, idCF1: idBH2, "nope": ""} {
		if got := render.StoryOf(b, id); got != want {
			t.Errorf("StoryOf(%s) = %q, want %q", id, got, want)
		}
	}
}
