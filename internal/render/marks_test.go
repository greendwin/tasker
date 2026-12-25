package render_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// markColumns is the column, counted from zero, of "<<<" on each row that has
// one, by the row's title.
func markColumns(out string) map[string]int {
	cols := map[string]int{}
	for _, l := range strings.Split(out, "\n") {
		if i := strings.Index(l, "<<<"); i >= 0 {
			title := strings.Fields(strings.SplitN(l, ": ", 2)[1])[0]
			cols[title] = utf8.RuneCountInString(l[:i])
		}
	}
	return cols
}

// The markers of a category group line up after its longest marked row; a row
// over 100 columns moves no other, and another group has its own column.
func TestMarkersLineUpPerGroup(t *testing.T) {
	t.Parallel()

	mk := func(id, alias, cat, title string) taskSpec {
		return taskSpec{id: strings.Repeat(id, 10), alias: alias, ord: id[:1], cat: cat, title: title, status: task.StatusPending}
	}
	long := "long " + strings.Repeat("é", 65)       // 2+4+70 = 76 columns
	tooLong := "tooLong " + strings.Repeat("x", 95) // 109 columns
	specs := []taskSpec{
		mk("aaaa", "a0", "one", "short"), mk("bbbb", "b0", "one", long),
		mk("cccc", "c0", "one", tooLong), mk("dddd", "d0", "one", "unmarked "+strings.Repeat("y", 80)),
		mk("eeee", "e0", "two", "other"),
	}
	b := board(t, specs...)
	hl := map[string]bool{}
	for _, s := range specs {
		hl[s.id] = !strings.HasPrefix(s.title, "unmarked")
	}
	want := map[string]int{"short": 77, "long": 77, "tooLong": 110, "other": 57}
	for _, colour := range []bool{false, true} {
		out := render.List(b, render.Options{Highlight: hl, Color: colour})
		if colour {
			out = stripANSI(out)
		}
		got := markColumns(out)
		if len(got) != len(want) {
			t.Errorf("colour %v: marked %v, want %v", colour, got, want)
		}
		for title, col := range want {
			if got[title] != col {
				t.Errorf("colour %v: %s's marker is at %d, want %d\n%s", colour, title, got[title], col, out)
			}
		}
	}
}
