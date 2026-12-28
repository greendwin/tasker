package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

func TestTreeShowsTheListRowsAndAStatusBar(t *testing.T) {
	b := standardBoard(t)
	m := sized(New(source(b), Options{}), 120, 12)
	got := plainScreen(m)
	if len(got) != 12 {
		t.Fatalf("screen has %d lines, want 12", len(got))
	}
	want := render.Lines(b, render.Visibility{TUI: true, Folded: map[string]bool{}}, render.Options{})
	row := 0
	for i, l := range want {
		if i > 0 && l.TaskID == "" {
			if got[row] != "" {
				t.Errorf("row %d = %q, want a blank row before the header", row, got[row])
			}
			row++
		}
		if g := strings.TrimRight(got[row], " "); g != "  "+l.Text {
			t.Errorf("row %d = %q, want %q", row, g, l.Text)
		}
		row++
	}
	if !strings.HasPrefix(want[0].Text, "▾ backend") {
		t.Errorf("header = %q, want a ▾ glyph", want[0].Text)
	}
	if g, w := strings.TrimRight(got[11], " "), strings.TrimRight(ansi.Truncate("  s reset  d done  enter edit  c new  space mark  m move  ? keys", 120, ""), " "); g != w {
		t.Errorf("status bar = %q, want %q", g, w)
	}
}

func TestCursorStartsOnTheFirstTaskRow(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	if id := m.cursorLine().TaskID; id != idAB1 {
		t.Errorf("cursor on %q, want ab1", id)
	}
}

func TestCursorMovesAndStopsAtTheEnds(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	send(m, "up", "up")
	if l := m.cursorLine(); l.TaskID != "" || l.Cat != "legacy:backend" {
		t.Errorf("up twice: cursor on %+v, want the backend header", l)
	}
	send(m, "down")
	if m.cursorLine().TaskID != idAB1 {
		t.Error("down: not on ab1")
	}
	send(m, "j", "j")
	if m.cursorLine().TaskID != idAE2 {
		t.Error("j j: not on ae2")
	}
	send(m, "k")
	if m.cursorLine().TaskID != idAD7 {
		t.Error("k: not on ad7")
	}
	for _, k := range []string{"end", "G"} {
		send(m, "home", k, "down")
		if m.cursorLine().TaskID != idZZ1 {
			t.Errorf("%s then down: cursor on %q, want zz1", k, m.cursorLine().TaskID)
		}
	}
	send(m, "g")
	if m.cursor != 0 {
		t.Errorf("g: cursor %d, want 0", m.cursor)
	}
	send(m, "end", "home")
	if m.cursor != 0 {
		t.Errorf("home: cursor %d, want 0", m.cursor)
	}
}

func TestCtrlArrowsJumpBetweenCategories(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 20)
	var headers []int
	for i, l := range m.lines {
		if m.isHeader(l) {
			headers = append(headers, i)
		}
	}
	if len(headers) < 2 {
		t.Fatalf("standard board has %d headers, want at least 2", len(headers))
	}
	first, second, last := headers[0], headers[1], headers[len(headers)-1]
	m.moveTo(second + 1)
	for _, step := range []struct {
		key  string
		want int
	}{{"ctrl+up", second}, {"ctrl+up", first}, {"ctrl+up", first}} {
		send(m, step.key)
		if m.cursor != step.want {
			t.Fatalf("%s: cursor %d, want %d", step.key, m.cursor, step.want)
		}
	}
	send(m, "ctrl+down")
	if m.cursor != second {
		t.Errorf("ctrl+down from the first header: cursor %d, want %d", m.cursor, second)
	}
	m.moveTo(last)
	send(m, "ctrl+down")
	if m.cursor != last {
		t.Errorf("ctrl+down on the last header: cursor %d, want %d", m.cursor, last)
	}
}

func TestCursorRowIsReverseVideo(t *testing.T) {
	for _, color := range []bool{false, true} {
		m := sized(New(source(standardBoard(t)), Options{Color: color}), 80, 12)
		lines := strings.Split(m.screen(), "\n")
		for i, l := range lines {
			if i == m.displayRow(m.cursor)-m.top {
				if !strings.HasPrefix(l, "\x1b[7m") || !strings.HasSuffix(l, "\x1b[27m") {
					t.Errorf("color %v: cursor line %q not in reverse video", color, l)
				}
				if w := ansi.StringWidth(l); w != 79 {
					t.Errorf("color %v: cursor line width %d, want 79", color, w)
				}
			} else if strings.Contains(l, "\x1b[7m") {
				t.Errorf("color %v: line %d is also reverse video", color, i)
			}
		}
	}
}

// x5: a terminal that colours its padding to match a full-width row on the top
// edge must not see one, so every highlighted row leaves its last cell plain.
func TestHighlightedRowsLeaveTheLastCellPlain(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		keys []string
	}{
		{"cursor", nil},
		{"edit box", []string{"e"}},
		{"new-task row", []string{"c"}},
		{"placeholder", []string{"m"}},
	} {
		for _, detail := range []bool{false, true} {
			for _, w := range []int{1, 2, 5, 20, 80} {
				m := New(source(standardBoard(t)), Options{})
				cursorTo(t, m, idAD7, "")
				send(m, c.keys...)
				m.detail = detail
				sized(m, w, 12)
				pane := w
				if detail {
					if pane, _ = m.layout(); pane == 0 {
						continue // the panel takes the whole width
					}
				}
				lit := 0
				rows := strings.Split(m.screen(), "\n")
				for i, l := range rows[:m.treeHeight()] {
					cells := reversed(l)
					if slices.Contains(cells, true) {
						lit++
					}
					if len(cells) >= pane && cells[pane-1] {
						t.Errorf("%s, detail %v, width %d: row %d is highlighted to the edge: %q", c.name, detail, w, i, l)
					}
				}
				if w >= 20 && lit == 0 {
					t.Errorf("%s, detail %v, width %d: no highlighted row", c.name, detail, w)
				}
			}
		}
	}
}

// x5: a long title is cut at the same cell with and without the cursor.
func TestALongTitleIsCutAlikeUnderTheCursor(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 16, 12)
	cursorTo(t, m, idAD7, "")
	r := m.displayRow(m.cursor) - m.top
	on := strings.TrimRight(plainScreen(m)[r], " ")
	send(m, "k")
	if off := strings.TrimRight(plainScreen(m)[r], " "); on != off || !strings.HasSuffix(on, "…") {
		t.Errorf("under the cursor %q, without it %q; want the same cut", on, off)
	}
}

func shows(m *Model, alias string) bool {
	for _, l := range plainScreen(m) {
		if strings.Contains(l, alias+":") {
			return true
		}
	}
	return false
}

func TestHAndLFoldAndUnfoldAHeader(t *testing.T) {
	for _, keys := range [][2]string{{"left", "right"}, {"h", "l"}} {
		m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
		cursorTo(t, m, "", "legacy:backend")
		send(m, keys[0])
		if !strings.HasPrefix(plainScreen(m)[0], "  ▸ backend") {
			t.Errorf("%s: header %q, want folded", keys[0], plainScreen(m)[0])
		}
		for _, a := range []string{"ab1", "ac3", "ad7", "ae2", "af9"} {
			if shows(m, a) {
				t.Errorf("%s: %s still shown", keys[0], a)
			}
		}
		if l := m.cursorLine(); l.TaskID != "" || l.Cat != "legacy:backend" {
			t.Errorf("%s: cursor moved to %+v", keys[0], l)
		}
		send(m, keys[1])
		if !strings.HasPrefix(plainScreen(m)[0], "  ▾ backend") || !shows(m, "af9") {
			t.Errorf("%s: not unfolded", keys[1])
		}
	}
}

func TestCapitalATogglesClosedTasksAndKeepsTheCursorTask(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	cursorTo(t, m, idAD7, "")
	send(m, "A")
	if m.cursorLine().TaskID != idAD7 {
		t.Errorf("A: cursor on %q, want ad7", m.cursorLine().TaskID)
	}
	screen := strings.Join(plainScreen(m), "\n")
	if !strings.Contains(screen, "ac3: [x]") || !strings.Contains(screen, "cj5: [ ]") {
		t.Errorf("A: closed task or pending marker missing:\n%s", screen)
	}

	cursorTo(t, m, idAC3, "")
	i := m.cursor
	send(m, "A")
	if shows(m, "ac3") {
		t.Error("A again: ac3 still shown")
	}
	if m.cursor != i {
		t.Errorf("cursor at %d, want %d (the line that took ac3's place)", m.cursor, i)
	}
}

func TestTreeScrollsToKeepTheCursorVisible(t *testing.T) {
	var specs []taskSpec
	for i := 0; i < 30; i++ {
		specs = append(specs, taskSpec{
			id:    fmt.Sprintf("%07d", i) + strings.Repeat("0", 33),
			alias: task.AliasSeq(i),
			title: "story " + string(rune('A'+i)),
			ord:   string(rune('a'+i/26)) + string(rune('a'+i%26)),
		})
	}
	m := sized(New(source(board(t, specs...)), Options{}), 80, 6)
	for i := 0; i < 12; i++ {
		send(m, "down")
	}
	if !strings.Contains(m.screen(), "\x1b[7m") {
		t.Fatal("cursor row scrolled off screen")
	}
	if m.cursor != 12 {
		t.Fatalf("cursor %d, want 12", m.cursor)
	}
	send(m, "pgup")
	if m.cursor != 7 {
		t.Errorf("pgup: cursor %d, want 7", m.cursor)
	}
	send(m, "pgdown", "pgdown")
	if m.cursor != 17 {
		t.Errorf("pgdown twice: cursor %d, want 17", m.cursor)
	}
	if !strings.Contains(m.screen(), "\x1b[7m") {
		t.Error("cursor row off screen after pgdown")
	}
}

func TestNoLineIsWiderThanTheWindow(t *testing.T) {
	b := board(t,
		taskSpec{id: idAB1, alias: "ab1", title: strings.Repeat("x", 100), ord: "a", cat: "backend"},
		taskSpec{id: idAD7, alias: "ad7", title: strings.Repeat("漢字のタイトル", 10), ord: "b", cat: "backend"},
	)
	for _, color := range []bool{false, true} {
		m := sized(New(source(b), Options{Color: color}), 30, 8)
		for i, l := range strings.Split(m.screen(), "\n") {
			if w := ansi.StringWidth(l); w > 30 {
				t.Errorf("color %v: line %d width %d > 30: %q", color, i, w, l)
			}
		}
		for _, l := range plainScreen(m)[1:3] {
			if !strings.HasSuffix(strings.TrimRight(l, " "), "…") {
				t.Errorf("color %v: truncated row %q has no ellipsis", color, l)
			}
		}
	}
}

func TestEmptyBoardSaysNoTasks(t *testing.T) {
	closed := board(t, taskSpec{id: idAB1, alias: "ab1", title: "Done", ord: "a", status: task.StatusDone})
	for _, b := range []*task.Board{board(t), closed} {
		m := sized(New(source(b), Options{}), 40, 5)
		if got := strings.TrimRight(plainScreen(m)[0], " "); got != "No tasks to show." {
			t.Errorf("line 0 = %q", got)
		}
		send(m, "down", "enter", "end", "a", "a", "up")
	}
}

func TestDegenerateSizesDoNotPanic(t *testing.T) {
	m := New(source(standardBoard(t)), Options{})
	if s := m.screen(); s != "" {
		t.Errorf("unsized screen = %q, want empty", s)
	}
	send(m, "down", "enter", "a")
	for _, sz := range [][2]int{{1, 1}, {10, 2}, {5, 1}, {0, 0}} {
		sized(m, sz[0], sz[1])
		send(m, "down", "pgdown", "end", "enter")
		s := m.screen()
		if n := len(strings.Split(s, "\n")); s != "" && n > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], n)
		}
		for _, l := range strings.Split(s, "\n") {
			if ansi.StringWidth(l) > sz[0] {
				t.Errorf("%dx%d: line %q too wide", sz[0], sz[1], l)
			}
		}
	}
}

func TestQQuits(t *testing.T) {
	for _, k := range []string{"q", "ctrl+c"} {
		m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
		cmd := send(m, k)
		if cmd == nil {
			t.Fatalf("%s: no command", k)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("%s: command does not quit", k)
		}
	}
}

// d9: pgup/pgdn move by screen rows; the blank row between categories counts.
func TestPageKeysStepByScreenRows(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 5) // tree height 4
	cursorTo(t, m, idAD7, "")
	start := m.cursor
	rows := m.displayRows()
	r := m.displayRow(start) + 4
	if r >= len(rows) {
		t.Fatalf("board too short: %d rows", len(rows))
	}
	want := rows[r]
	if want < 0 {
		want = rows[r+1]
	}
	if want == start+4 {
		t.Fatalf("fixture has no blank row in the page; the test proves nothing")
	}
	send(m, "pgdown")
	if m.cursor != want {
		t.Errorf("pgdown: cursor on line %d, want %d", m.cursor, want)
	}
	send(m, "pgup")
	if m.cursor != start {
		t.Errorf("pgup: cursor on line %d, want %d", m.cursor, start)
	}
}

// i4: pgup whose page ends on a blank row lands on the line above it, the
// last row of the group above, as lineAtRow resolves a blank row going up.
func TestPageUpOntoABlankRowLandsOnTheLineAboveIt(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 5)
	rows := m.displayRows()
	start, r := -1, -1
	for i := range m.lines {
		if x := m.displayRow(i) - m.treeHeight(); x > 0 && rows[x] < 0 {
			start, r = i, x
			break
		}
	}
	if start < 0 {
		t.Fatal("no line whose page up ends on a blank row; the test proves nothing")
	}
	m.moveTo(start)
	send(m, "pgup")
	if want := rows[r-1]; m.cursor != want {
		t.Errorf("pgup from line %d: cursor on line %d, want %d", start, m.cursor, want)
	}
}

func TestCtrlDownFromATaskRowLandsOnTheNextHeader(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 20)
	cursorTo(t, m, idAD7, "")
	send(m, "ctrl+down")
	// tooling's header comes right after backend's last row.
	if want := m.lineOf(idAF9) + 1; m.cursor != want || !m.isHeader(m.cursorLine()) {
		t.Errorf("cursor %d (header %t), want the header at %d", m.cursor, m.isHeader(m.cursorLine()), want)
	}
}

func TestCtrlArrowsJumpAFoldedCategory(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 20)
	var headers []int
	for i, l := range m.lines {
		if m.isHeader(l) {
			headers = append(headers, i)
		}
	}
	m.moveTo(headers[0])
	send(m, "left")
	if len(m.folded) != 1 {
		t.Fatalf("folded = %v, want the first category folded", m.folded)
	}
	var after []int
	for i, l := range m.lines {
		if m.isHeader(l) {
			after = append(after, i)
		}
	}
	if len(after) != len(headers) || after[1] != after[0]+1 {
		t.Fatalf("headers %v after folding, want the folded one right before the next", after)
	}
	send(m, "ctrl+down")
	if m.cursor != after[1] {
		t.Errorf("ctrl+down over the folded category: cursor %d, want %d", m.cursor, after[1])
	}
	send(m, "ctrl+up")
	if m.cursor != after[0] {
		t.Errorf("ctrl+up back onto the folded header: cursor %d, want %d", m.cursor, after[0])
	}
}

func TestCtrlArrowsOnAnEmptyBoard(t *testing.T) {
	t.Parallel()
	m := sized(New(source(task.NewBoard(nil)), Options{}), 80, 20)
	cur := m.cursor
	for _, k := range []string{"ctrl+up", "ctrl+down"} {
		send(m, k)
		if m.cursor != cur {
			t.Errorf("%s moved the cursor from %d to %d", k, cur, m.cursor)
		}
	}
	m.screen()
}

func TestStatusBarFitsWithAMessageOfAnyLength(t *testing.T) {
	t.Parallel()

	m, _ := undoModel(t, 40)
	for n := 1; n <= 45; n++ {
		m.clearMsg()
		m.setNotice(strings.Repeat("x", n))
		if w := ansi.StringWidth(m.statusBar()); w > 40 {
			t.Errorf("a message of %d cells: the bar is %d cells wide, want at most 40", n, w)
		}
	}
}
