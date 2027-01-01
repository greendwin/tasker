package tui

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Every binding is drawn on exactly one window line: its own, or, joined,
// the line of the binding above it in its group. A line's key text is its
// first binding's win (show when empty) and its text that binding's help.
func TestKeyWindowItemsFollowTheTable(t *testing.T) {
	t.Parallel()
	covered := map[*binding]int{}
	groups := keyWindowGroups()
	if len(groups) != len(groupNames) {
		t.Fatalf("%d groups, want %d", len(groups), len(groupNames))
	}
	for gi, g := range groups {
		for _, it := range g {
			first := it.of[0]
			if int(first.group) != gi || first.joined {
				t.Errorf("item %q starts with %q (group %d, joined %v)", it.keys, first.show, first.group, first.joined)
			}
			want := first.win
			if want == "" {
				want = first.show
			}
			if it.keys != want || it.help != first.help || it.help == "" {
				t.Errorf("item %q %q, want %q %q", it.keys, it.help, want, first.help)
			}
			// A pair's window key names each of its bindings, the first
			// as it shows.
			if len(it.of) > 1 {
				words := strings.Fields(first.win)
				if first.win == "" || len(words) != len(it.of) || words[0] != first.show {
					t.Errorf("item %q of %d bindings: win %q does not name them, starting with %q", it.keys, len(it.of), first.win, first.show)
				}
			}
			for _, b := range it.of[1:] {
				if !b.joined || int(b.group) != gi || b.help != "" || b.win != "" {
					t.Errorf("item %q holds %q, which is not a joined binding of its group without help", it.keys, b.show)
				}
			}
			for _, b := range it.of {
				covered[b]++
			}
		}
	}
	table := keyTable()
	for i := range table {
		if n := covered[&table[i]]; n != 1 {
			t.Errorf("binding %q is on %d window lines", table[i].show, n)
		}
	}
}

// itemRe matches a window item: its key text, spaces, its text, with the key
// text starting the row's content or following a space.
func itemRe(it keyWindowItem) *regexp.Regexp {
	return regexp.MustCompile(`(?:^|[\s│])(` + regexp.QuoteMeta(it.keys) + `) +(` + regexp.QuoteMeta(it.help) + `)(?:$|\s)`)
}

// itemAt is the screen row of it and the cells before its key text and before
// its text, or row -1.
func itemAt(screen []string, it keyWindowItem) (row, keyX, helpX int) {
	re := itemRe(it)
	for r, l := range screen {
		if loc := re.FindStringSubmatchIndex(l); loc != nil {
			return r, ansi.StringWidth(l[:loc[2]]), ansi.StringWidth(l[:loc[4]])
		}
	}
	return -1, 0, 0
}

// onScreen fails for each item whose key text and text are not on one window
// row, and for each group heading that is missing.
func onScreen(t *testing.T, m *Model) {
	t.Helper()
	screen := plainScreen(m)
	all := strings.Join(screen, "\n")
	for gi, g := range groupNames {
		if !strings.Contains(all, g) || !strings.Contains(all, groupNote[gi]) {
			t.Errorf("window lacks group %q %q", g, groupNote[gi])
		}
	}
	for _, g := range keyWindowGroups() {
		for _, it := range g {
			if r, _, _ := itemAt(screen, it); r < 0 {
				t.Errorf("window lacks %q %q", it.keys, it.help)
			}
		}
	}
}

func TestKeyWindowShowsEveryKeyAt80x24(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {120, 60}} {
		m := sized(New(source(standardBoard(t)), Options{}), size[0], size[1])
		send(m, "?")
		onScreen(t, m)
		if strings.Contains(strings.Join(plainScreen(m), "\n"), keyWindowMore) {
			t.Errorf("%v: window says it is cut", size)
		}
	}
}

// headingXs is the distinct cells, inside the window's box, before each
// group heading on screen.
func headingXs(screen []string) map[int]bool {
	xs := map[int]bool{}
	for _, l := range screen {
		i, j := strings.Index(l, "│"), strings.LastIndex(l, "│")
		if i < 0 || j <= i {
			continue
		}
		in := " " + l[i+len("│"):j]
		for _, g := range groupNames {
			if k := strings.Index(in, "  "+g); k >= 0 {
				xs[ansi.StringWidth(in[:k])+2] = true
			}
		}
	}
	return xs
}

// The groups stand in 1 column below 80 cells, 2 from 80 and 3 from 120.
func TestKeyWindowColumns(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ w, h, cols int }{{70, 60, 1}, {80, 24, 2}, {119, 60, 2}, {120, 60, 3}} {
		m := sized(New(source(standardBoard(t)), Options{}), c.w, c.h)
		send(m, "?")
		screen := plainScreen(m)
		if xs := headingXs(screen); len(xs) != c.cols {
			t.Errorf("%dx%d: headings at %v, want %d columns:\n%s", c.w, c.h, xs, c.cols, strings.Join(screen, "\n"))
		}
		onScreen(t, m)
	}
}

// Within a column, the texts of the one-per-line items start at one cell.
func TestKeyWindowKeyColumnAligned(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{70, 60}, {80, 24}, {120, 60}} {
		m := sized(New(source(standardBoard(t)), Options{}), size[0], size[1])
		send(m, "?")
		screen := plainScreen(m)
		helpX := map[int]int{} // key x (one per column) -> text x
		for gi, g := range keyWindowGroups() {
			if groupFlow[gi] > 0 {
				continue
			}
			for _, it := range g {
				r, kx, hx := itemAt(screen, it)
				if r < 0 {
					t.Errorf("%v: window lacks %q %q", size, it.keys, it.help)
					continue
				}
				if x, ok := helpX[kx]; ok && x != hx {
					t.Errorf("%v: %q text at %d, its column's at %d", size, it.keys, hx, x)
				}
				helpX[kx] = hx
			}
		}
	}
}

// Groups that do not fit in the columns the width asks for go in fewer.
func TestKeyWindowFewerColumnsWhenNarrow(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 120, 60)
	wide, narrow := m.keyWindowBody(120, 116), m.keyWindowBody(120, 80)
	for _, l := range narrow {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("line %q is %d cells, want 80 at most", l, w)
		}
	}
	if len(narrow) <= len(wide) {
		t.Errorf("%d rows in 80 cells, %d in 116: want fewer columns, so more rows", len(narrow), len(wide))
	}
}

func TestKeyWindowFitsTheWidth(t *testing.T) {
	t.Parallel()
	for _, w := range []int{60, 80, 120} {
		m := sized(New(source(standardBoard(t)), Options{}), w, 24)
		send(m, "?")
		for _, l := range plainScreen(m) {
			if lw := ansi.StringWidth(l); lw > w {
				t.Errorf("%d wide: line %q is %d cells", w, l, lw)
			}
		}
	}
}

func TestKeyWindowSaysWhenCut(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	send(m, "?")
	s := plainScreen(m)
	all := strings.Join(s, "\n")
	if !strings.Contains(all, keyWindowMore) || !strings.Contains(all, keyWindowClose) {
		t.Errorf("cut window lacks its marker or close line:\n%s", all)
	}
	if len(s) > 12 {
		t.Errorf("%d lines", len(s))
	}
}

func TestKeyWindowStatusBar(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 24)
	send(m, "?")
	if got := statusLine(m); !strings.HasPrefix(got, "esc ? q close") {
		t.Errorf("status bar = %q", got)
	}
}

func TestKeyWindowCloses(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 120, 60)
	cur := m.cursor
	for _, k := range []string{"esc", "?", "q"} {
		send(m, "?", "j")
		if m.mode != modeKeys || m.cursor != cur {
			t.Fatalf("%s: mode %v cursor %d, want the window open at %d", k, m.mode, m.cursor, cur)
		}
		if cmd := send(m, k); cmd != nil || m.mode != modeNormal {
			t.Errorf("%s: mode %v cmd %v, want the window closed", k, m.mode, cmd)
		}
	}
}

func TestKeyWindowOnTinyTerminal(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 20, 5)
	send(m, "?")
	for _, l := range plainScreen(m) {
		if w := ansi.StringWidth(l); w > 20 {
			t.Errorf("line %q is %d cells", l, w)
		}
	}
}

func TestKeyWindowShape(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 30)
	send(m, "?")
	s := strings.Join(plainScreen(m), "\n")
	for _, want := range []string{"keys", "status  (press again to reset)", "s start", "R reset",
		"m M", "move / under a parent", "enter e", "edit the title", "ctrl+d u", "F2 F3 F4", "active / todo / review", "ctrl+s t r", "clear filter / marks", "marking and moving", "ctrl+v p o", "attach / open image", "L n", "edit labels / comment", "esc / ? / q close"} {
		if !strings.Contains(s, want) {
			t.Errorf("window lacks %q", want)
		}
	}
}

// ctrl+c quits from the key window, as it does everywhere else.
func TestKeyWindowCtrlCQuits(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 120, 60)
	send(m, "?")
	cmd := send(m, "ctrl+c")
	if cmd == nil {
		t.Fatal("ctrl+c with the window open returned no command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("ctrl+c returned %T, want tea.QuitMsg", cmd())
	}
}

// A blank line sets off every group from the one above it in its column; the
// first group of a column starts on the window's first row.
func TestKeyWindowBlankLineBetweenGroups(t *testing.T) {
	t.Parallel()
	m := &Model{}
	for _, w := range []int{70, 80, 120} {
		body := m.keyWindowBody(w, w-4)
		for gi, name := range groupNames {
			found := false
			for r, l := range body {
				x := headingIndex(ansi.Strip(l), name)
				if x < 0 {
					continue
				}
				found = true
				if r == 0 {
					break
				}
				above := []rune(ansi.Strip(body[r-1]))
				cx := len([]rune(ansi.Strip(l)[:x]))
				seg := ""
				if cx < len(above) {
					seg = string(above[cx:min(cx+len(name), len(above))])
				}
				if strings.TrimSpace(seg) != "" {
					t.Errorf("%d wide: group %d %q has %q right above it, want a blank line", w, gi, name, seg)
				}
				break
			}
			if !found {
				t.Errorf("%d wide: group %q missing", w, name)
			}
		}
	}
}

// headingIndex is where name starts in l as a whole word ("view" but not the
// one inside "review"), or -1.
func headingIndex(l, name string) int {
	for off := 0; ; {
		i := strings.Index(l[off:], name)
		if i < 0 {
			return -1
		}
		i += off
		if i == 0 || l[i-1] == ' ' {
			return i
		}
		off = i + 1
	}
}

// At every tiny size the screen keeps to its width and height, and the box,
// when it has room for its edges, is closed on the right.
func TestKeyWindowOnTinySizes(t *testing.T) {
	t.Parallel()
	for _, color := range []bool{false, true} {
		for w := 1; w <= 10; w++ {
			for h := 1; h <= 6; h++ {
				m := sized(New(source(standardBoard(t)), Options{Color: color}), w, h)
				send(m, "?")
				s := plainScreen(m)
				if len(s) > h {
					t.Errorf("%dx%d color=%t: %d lines", w, h, color, len(s))
				}
				for _, l := range s {
					if lw := ansi.StringWidth(l); lw > w {
						t.Errorf("%dx%d color=%t: line %q is %d cells", w, h, color, l, lw)
					}
				}
				win := m.keyWindowLines(w, h)
				if len(win) > h {
					t.Errorf("%dx%d: window has %d lines", w, h, len(win))
				}
				for _, l := range win {
					if lw := ansi.StringWidth(l); lw > w {
						t.Errorf("%dx%d: window line %q is %d cells", w, h, l, lw)
					}
				}
				if w >= 4 && h >= 3 {
					top, bottom := ansi.Strip(win[0]), ansi.Strip(win[len(win)-1])
					if !strings.HasSuffix(top, "┐") || ansi.StringWidth(top) != ansi.StringWidth(bottom) {
						t.Errorf("%dx%d: top %q does not match bottom %q", w, h, top, bottom)
					}
				}
			}
		}
	}
}

// A window cut short says so whenever it has room for a body row.
func TestKeyWindowCutSaysSoAtAnyHeight(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 24)
	for h := 4; h <= 8; h++ {
		win := strings.Join(m.keyWindowLines(80, h), "\n")
		if !strings.Contains(ansi.Strip(win), keyWindowMore) {
			t.Errorf("height %d: cut window lacks %q:\n%s", h, keyWindowMore, win)
		}
	}
}

// reversed is, for each cell of line, whether reverse video is on there.
func reversed(line string) []bool {
	var out []bool
	on := false
	for _, part := range sgrRe.Split(line, -1) {
		out = append(out, make([]bool, ansi.StringWidth(part))...)
		for i := len(out) - ansi.StringWidth(part); i < len(out); i++ {
			out[i] = on
		}
		line = line[len(part):]
		if m := sgrRe.FindString(line); m != "" {
			line = line[len(m):]
			for _, p := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(m, "\x1b["), "m"), ";") {
				switch p {
				case "7":
					on = true
				case "27", "0", "":
					on = false
				}
			}
		}
	}
	return out
}

var sgrRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// The cursor row keeps its reverse video right of the window, colour on.
func TestKeyWindowKeepsTheCursorRowStyle(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{Color: true}), 200, 14)
	send(m, "?")
	win := m.keyWindowLines(m.width, m.treeHeight())
	ww := ansi.StringWidth(win[0])
	x, y := (m.width-ww)/2, (m.treeHeight()-len(win))/2
	row := m.displayRow(m.cursor) - m.top
	if row < y || row >= y+len(win) {
		t.Fatalf("cursor row %d is not under the window (rows %d..%d)", row, y, y+len(win)-1)
	}
	cells := reversed(strings.Split(m.screen(), "\n")[row])
	for i, rev := range cells[:m.width-1] { // the last column is never highlighted
		if inBox := i >= x && i < x+ww; rev == inBox {
			t.Fatalf("cell %d of the cursor row: reverse %t, in the window %t\n%q", i, rev, inBox, strings.Split(m.screen(), "\n")[row])
		}
	}
}

// bottomEdges is the screen rows that hold the window's bottom edge.
func bottomEdges(screen []string) []string {
	var out []string
	for _, l := range screen {
		if strings.Contains(l, "└") {
			out = append(out, l)
		}
	}
	return out
}

func keyWindowScreen(t *testing.T, version string, w, h int) []string {
	t.Helper()
	m := sized(New(source(standardBoard(t)), Options{Version: version}), w, h)
	send(m, "?")
	return plainScreen(m)
}

func TestKeyWindowCarriesTheVersion(t *testing.T) {
	t.Parallel()
	with, without := keyWindowScreen(t, "0.7.0", 80, 30), keyWindowScreen(t, "", 80, 30)
	got, plain := bottomEdges(with), bottomEdges(without)
	if len(got) != 1 || !strings.Contains(got[0], "└─") || !strings.Contains(got[0], "─ 0.7.0 ─┘") {
		t.Fatalf("bottom edge = %q, want the version near its right corner", got)
	}
	if len(plain) != 1 || !strings.Contains(plain[0], "───┘") {
		t.Fatalf("bottom edge without a version = %q", plain)
	}
	// The version takes no row and no column: only the edge's text differs.
	for i := range without {
		if without[i] == plain[0] {
			if a, b := ansi.StringWidth(with[i]), ansi.StringWidth(without[i]); a != b {
				t.Errorf("edge is %d cells wide, %d without the version", a, b)
			}
			continue
		}
		if with[i] != without[i] {
			t.Errorf("row %d = %q, want %q", i, with[i], without[i])
		}
	}

	m := sized(New(source(standardBoard(t)), Options{Color: true, Version: "0.7.0"}), 80, 30)
	send(m, "?")
	if want := m.styles().Count(" 0.7.0 "); !strings.Contains(m.screen(), want) {
		t.Errorf("the version is not dim: %q not on screen", want)
	}
}

func TestKeyWindowVersionThatDoesNotFit(t *testing.T) {
	t.Parallel()
	const long = "v0.7.1-0.20261224101010-f6c2c04babcd+dirty"
	fits := 0
	for w := 10; w <= 100; w++ {
		with, without := keyWindowScreen(t, long, w, 30), keyWindowScreen(t, "", w, 30)
		for i, l := range with {
			if ansi.StringWidth(l) > w {
				t.Errorf("width %d: row %q is wider than the window", w, l)
			}
			if strings.Contains(l, "─ "+long+" ─┘") {
				fits++
			} else if l != without[i] {
				t.Errorf("width %d: row = %q, want %q", w, l, without[i])
			}
		}
	}
	if fits == 0 || fits == 91 {
		t.Errorf("the version fits at %d of 91 widths, want some and not all", fits)
	}
}

func TestKeyWindowNamesTheNewerVersion(t *testing.T) {
	t.Parallel()
	const want = "─ 0.7.1 · 0.8.0 available ─┘"
	for _, w := range []int{60, 80, 160} {
		m := sized(New(source(standardBoard(t)), Options{Version: "0.7.1"}), w, 40)
		m.Update(newVersionMsg("0.8.0"))
		send(m, "?")
		if got := bottomEdges(plainScreen(m)); len(got) != 1 || !strings.Contains(got[0], want) {
			t.Errorf("width %d: bottom edge = %q, want %q", w, got, want)
		}
	}

	m := sized(New(source(standardBoard(t)), Options{Color: true, Version: "0.7.1"}), 80, 40)
	m.Update(newVersionMsg("0.8.0"))
	send(m, "?")
	st := m.styles()
	if want := st.Count(" 0.7.1 · ") + st.Success("0.8.0 available") + " ─┘"; !strings.Contains(m.screen(), want) {
		t.Errorf("the newer version is not green beside a dim one: %q not on screen", want)
	}
}
