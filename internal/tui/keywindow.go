package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const keyWindowClose = "esc / ? / q close"

// keyWindowGroups is the table's items per group, in groupNames order and
// table order within a group; each item is {show, help}.
func keyWindowGroups() [][][2]string {
	groups := make([][][2]string, len(groupNames))
	for _, b := range keyTable() {
		groups[b.group] = append(groups[b.group], [2]string{b.show, b.help})
	}
	return groups
}

// keyWindowItems is {show, help} of every binding, group by group.
func keyWindowItems() [][2]string {
	var out [][2]string
	for _, g := range keyWindowGroups() {
		out = append(out, g...)
	}
	return out
}

// keysHints is the status bar while the key window is open.
const keysHints = "esc ? q close"

// keyWindowMore is the last body row of a window cut short.
const keyWindowMore = "… more on a taller terminal"

// keyWindowLines is the key window: a box titled "keys", one row group per
// binding group (the heading on the left, its items flowing to the right and
// wrapping), ending in how to close it. No line is wider than w and there are
// at most h of them; a window cut to fit says so on its last body row.
func (m *Model) keyWindowLines(w, h int) []string {
	st := m.styles()
	groups := keyWindowGroups()
	avail := max(w-4, 0)
	hw := 0
	for gi, g := range groups {
		if len(g) > 0 {
			hw = max(hw, ansi.StringWidth(groupNames[gi]))
		}
	}
	const gap = "  "
	var body []string
	for gi, g := range groups {
		if len(g) == 0 {
			continue
		}
		var rows []string
		var cur string
		curW := 0
		for _, it := range g {
			cell := st.Command(it[0]) + " " + it[1]
			cw := ansi.StringWidth(it[0]) + 1 + ansi.StringWidth(it[1])
			if curW > 0 && hw+1+curW+len(gap)+cw > avail {
				rows = append(rows, cur)
				cur, curW = "", 0
			}
			if curW > 0 {
				cur += gap
				curW += len(gap)
			}
			cur += cell
			curW += cw
		}
		rows = append(rows, cur)
		for r, row := range rows {
			head := ""
			if r == 0 {
				head = st.Section(groupNames[gi])
			}
			body = append(body, pad(head, hw)+" "+row)
		}
	}
	inner := 0
	for _, l := range body {
		inner = max(inner, ansi.StringWidth(l))
	}
	inner = max(min(max(inner, ansi.StringWidth(keyWindowClose)), avail), 0)
	closeRow := st.Count(keyWindowClose)

	// Rows above the close line; a cut window gives one to the marker.
	room := h - 3
	switch {
	case len(body) <= room:
	case room >= 2:
		body = append(body[:room-1], st.Count(keyWindowMore))
	default:
		body = body[:max(room, 0)]
	}
	body = append(body, closeRow)

	title := "┌─ keys "
	lines := []string{title + strings.Repeat("─", max(inner+3-ansi.StringWidth(title), 0)) + "┐"}
	for _, l := range body {
		lines = append(lines, "│ "+pad(ansi.Truncate(l, inner, "…"), inner)+" │")
	}
	lines = append(lines, "└"+strings.Repeat("─", inner+2)+"┘")
	if len(lines) > h { // too small for a box: its top and bottom edges go
		lines = lines[:max(h, 0)]
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "")
	}
	return lines
}

// overlayKeyWindow draws the window, centred, over the tree rows in out.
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
