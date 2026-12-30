package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const keyWindowClose = "esc / ? / q close"

// keyWindowTitle opens the window's top edge.
const keyWindowTitle = "─ keys "

// keyWindowItem is one line of the key window: its key text and wording,
// and the bindings it stands for (the first, then any joined to it).
type keyWindowItem struct {
	keys, help string
	of         []*binding
}

// keyWindowGroups is the window's items per group, in groupNames order and
// table order within a group. A joined binding goes on the item of the table
// row right above it, when that row has a win to name it; otherwise it is an
// item of its own, without wording, which TestKeyWindowItemsFollowTheTable
// fails.
func keyWindowGroups() [][]keyWindowItem {
	groups := make([][]keyWindowItem, len(groupNames))
	table := keyTable()
	for i := range table {
		b := &table[i]
		g := groups[b.group]
		if b.joined && len(g) > 0 {
			last := &g[len(g)-1]
			if last.of[0].win != "" && last.of[len(last.of)-1] == &table[i-1] {
				last.of = append(last.of, b)
				continue
			}
		}
		keys := b.win
		if keys == "" {
			keys = b.show
		}
		groups[b.group] = append(g, keyWindowItem{keys: keys, help: b.help, of: []*binding{b}})
	}
	return groups
}

// keysHints is the status bar while the key window is open.
var keysHints = []hint{{"esc ? q", "close"}}

// keyWindowMore is the last body row of a window cut short.
const keyWindowMore = "… more on a taller terminal"

// keyWindowCols is how many columns of groups the window tries at width w.
// Two columns at 80 wide use all 76 inner cells, so a longer window text in
// keyTable drops 80 wide to one column (TestKeyWindowShowsEveryKeyAt80x24
// guards this).
func keyWindowCols(w int) int {
	switch {
	case w >= 120:
		return 3
	case w >= 80:
		return 2
	}
	return 1
}

// Gaps in the key window: between columns, between an item's key column and
// its text, and between the items of a flowing group.
const (
	keyColGap  = "   "
	keyHelpGap = "  "
	keyFlowGap = "  "
)

// keyGroupHeight is the window lines group g takes: the blank line above it,
// its heading and its items. A column's first group has no blank line, so a
// column is one line shorter than its groups' sum; that is the same for every
// column, so it does not change how they balance.
func keyGroupHeight(g int, items []keyWindowItem) int {
	if len(items) == 0 {
		return 0
	}
	if f := groupFlow[g]; f > 0 {
		return 2 + (len(items)+f-1)/f
	}
	return 2 + len(items)
}

// splitGroups stacks the groups, whole and in order, into at most n columns
// as even in height as can be; each column is a list of group indexes.
func splitGroups(heights []int, n int) [][]int {
	var gs []int
	for g, h := range heights {
		if h > 0 {
			gs = append(gs, g)
		}
	}
	// best(i, k) is the lowest tallest column for gs[i:] in k columns, and
	// those columns.
	var best func(i, k int) (int, [][]int)
	best = func(i, k int) (int, [][]int) {
		if k == 1 || len(gs)-i <= 1 {
			sum := 0
			for _, g := range gs[i:] {
				sum += heights[g]
			}
			return sum, [][]int{gs[i:]}
		}
		tall, cols := -1, [][]int(nil)
		sum := 0
		for j := i + 1; j < len(gs); j++ {
			sum += heights[gs[j-1]]
			rest, restCols := best(j, k-1)
			if t := max(sum, rest); tall < 0 || t < tall {
				tall, cols = t, append([][]int{gs[i:j]}, restCols...)
			}
		}
		return tall, cols
	}
	_, cols := best(0, n)
	return cols
}

// keyColumnLines is one column of the window: each group's heading and its
// items, a blank line between groups, the key texts of the one-per-line items
// padded to one width.
func (m *Model) keyColumnLines(groups [][]keyWindowItem, col []int) []string {
	st := m.styles()
	kw := 0
	for _, g := range col {
		if groupFlow[g] == 0 {
			for _, it := range groups[g] {
				kw = max(kw, ansi.StringWidth(it.keys))
			}
		}
	}
	var out []string
	for i, g := range col {
		if i > 0 {
			out = append(out, "")
		}
		head := st.Section(groupNames[g])
		if groupNote[g] != "" {
			head += "  " + st.Count(groupNote[g])
		}
		out = append(out, head)
		items := groups[g]
		f := groupFlow[g]
		if f == 0 {
			for _, it := range items {
				out = append(out, "  "+pad(st.Command(it.keys), kw)+keyHelpGap+it.help)
			}
			continue
		}
		// A flowing group: f items a line, each in a column as wide as
		// its widest item.
		cw := make([]int, f)
		for i, it := range items {
			cw[i%f] = max(cw[i%f], ansi.StringWidth(it.keys)+1+ansi.StringWidth(it.help))
		}
		for i := 0; i < len(items); i += f {
			row := items[i:min(i+f, len(items))]
			line := "  "
			for j, it := range row {
				cell := st.Command(it.keys) + " " + it.help
				if j < len(row)-1 {
					cell = pad(cell, cw[j]) + keyFlowGap
				}
				line += cell
			}
			out = append(out, line)
		}
	}
	return out
}

// keyWindowBody is the window's rows above its close line: the groups in
// as many columns as the width allows (see keyWindowCols) and fit in avail
// cells, fewer when they do not.
func (m *Model) keyWindowBody(w, avail int) []string {
	groups := keyWindowGroups()
	heights := make([]int, len(groups))
	for g, items := range groups {
		heights[g] = keyGroupHeight(g, items)
	}
	for n := keyWindowCols(w); ; n-- {
		cols := splitGroups(heights, n)
		lines := make([][]string, len(cols))
		widths := make([]int, len(cols))
		total := (len(cols) - 1) * len(keyColGap)
		for c, col := range cols {
			lines[c] = m.keyColumnLines(groups, col)
			for _, l := range lines[c] {
				widths[c] = max(widths[c], ansi.StringWidth(l))
			}
			total += widths[c]
		}
		if total <= avail || n == 1 {
			return sideBySide(lines, widths)
		}
	}
}

// sideBySide joins columns of lines row by row, each column padded to its
// width and followed by keyColGap.
func sideBySide(cols [][]string, widths []int) []string {
	rows := 0
	for _, c := range cols {
		rows = max(rows, len(c))
	}
	out := make([]string, rows)
	for r := range out {
		for c, col := range cols {
			cell := ""
			if r < len(col) {
				cell = col[r]
			}
			if c < len(cols)-1 {
				cell = pad(cell, widths[c]) + keyColGap
			}
			out[r] += cell
		}
	}
	return out
}

// keyWindowLines is the key window: a box titled "keys" holding the groups,
// each a heading over its items (see keyWindowBody), ending in how to close
// it. No line is wider than w and there are at most h of them; a window cut
// to fit says so on its last body row.
func (m *Model) keyWindowLines(w, h int) []string {
	st := m.styles()
	avail := max(w-4, 0)
	body := m.keyWindowBody(w, avail)
	inner := 0
	for _, l := range body {
		inner = max(inner, ansi.StringWidth(l))
	}
	inner = max(min(max(inner, ansi.StringWidth(keyWindowClose)), avail), 0)
	closeRow := st.Count(keyWindowClose)
	closeRow = strings.Repeat(" ", max(inner-ansi.StringWidth(keyWindowClose), 0)) + closeRow

	// Rows above the close line; a cut window gives one to the marker, even
	// when that is the only one.
	room := h - 3
	switch {
	case len(body) <= room:
	case room >= 1:
		body = append(body[:room-1], st.Count(keyWindowMore))
	default:
		body = body[:max(room, 0)]
	}
	body = append(body, closeRow)

	// The title goes on the top edge when it fits, else the edge is plain.
	top := keyWindowTitle
	if n := inner + 2 - ansi.StringWidth(top); n >= 0 {
		top += strings.Repeat("─", n)
	} else {
		top = strings.Repeat("─", inner+2)
	}
	lines := []string{"┌" + top + "┐"}
	for _, l := range body {
		lines = append(lines, "│ "+pad(ansi.Truncate(l, inner, "…"), inner)+" │")
	}
	// So does the version on the bottom edge, near its right corner, with a
	// newer one beside it when there is room for both.
	bottom := strings.Repeat("─", inner+2)
	for _, v := range m.versionTexts() {
		if n := inner + 2 - ansi.StringWidth(v) - 1; n >= 1 {
			bottom = strings.Repeat("─", n) + v + "─"
			break
		}
	}
	lines = append(lines, "└"+bottom+"┘")
	if len(lines) > h { // too small for a box: its top and bottom edges go
		lines = lines[:max(h, 0)]
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "")
	}
	return lines
}

// versionTexts is what the bottom edge may say, styled, the fullest first.
func (m *Model) versionTexts() []string {
	st, v := m.styles(), m.opts.Version
	if v == "" {
		return nil
	}
	texts := []string{st.Count(" " + v + " ")}
	if m.newVersion != "" {
		both := st.Count(" "+v+" · ") + st.Success(m.newVersion+" available") + " "
		texts = append([]string{both}, texts...)
	}
	return texts
}

// overlayKeyWindow draws the window, centred, over the tree rows in out. A
// row's styling right of the window holds because ansi.TruncateLeft keeps
// the escape sequences of the cells it cuts, and ansi.Truncate those after
// the cut, so the box starts in the row's final state; a styled cursor row
// keeps its reverse video on both sides (TestKeyWindowKeepsTheCursorRowStyle).
func (m *Model) overlayKeyWindow(out []string) []string {
	win := m.keyWindowLines(m.width, len(out))
	if len(win) == 0 {
		return out
	}
	ww := 0
	for _, l := range win {
		ww = max(ww, ansi.StringWidth(l))
	}
	x, y := (m.width-ww)/2, (len(out)-len(win))/2
	for i, l := range win {
		row := pad(out[y+i], m.width)
		out[y+i] = ansi.Truncate(row, x, "") + pad(l, ww) + ansi.TruncateLeft(row, x+ww, "")
	}
	return out
}
