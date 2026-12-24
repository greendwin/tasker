package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const keyWindowClose = "esc / ? close"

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

// keyWindowLines is the key window: a box titled "keys" with one heading per
// group, its items in as many columns as fit, ending in how to close it. No
// line is wider than w and there are at most h of them.
func (m *Model) keyWindowLines(w, h int) []string {
	st := m.styles()
	groups := keyWindowGroups()
	const gap, maxCols = 2, 2
	avail := max(w-4, 0)
	var body []string
	inner := 0
	for gi, g := range groups {
		if len(g) == 0 {
			continue
		}
		keyW, cellW := 0, 0
		for _, it := range g {
			keyW = max(keyW, ansi.StringWidth(it[0]))
		}
		for _, it := range g {
			cellW = max(cellW, keyW+2+ansi.StringWidth(it[1]))
		}
		cols := max(min((avail+gap)/(cellW+gap), maxCols), 1)
		inner = max(inner, min(cols*cellW+(cols-1)*gap, avail))
		if gi > 0 {
			body = append(body, "")
		}
		body = append(body, st.Section(groupNames[gi]))
		rows := (len(g) + cols - 1) / cols
		for r := 0; r < rows; r++ {
			var cells []string
			for c := 0; c < cols && c*rows+r < len(g); c++ {
				it := g[c*rows+r]
				cells = append(cells, pad(st.Command(it[0])+strings.Repeat(" ", keyW-ansi.StringWidth(it[0]))+"  "+it[1], cellW))
			}
			body = append(body, strings.Join(cells, strings.Repeat(" ", gap)))
		}
	}
	body = append(body, "", st.Count(keyWindowClose))

	title := "┌─ keys "
	lines := []string{title + strings.Repeat("─", max(inner+3-ansi.StringWidth(title), 0)) + "┐"}
	for _, l := range body {
		lines = append(lines, "│ "+pad(ansi.Truncate(l, inner, "…"), inner)+" │")
	}
	lines = append(lines, "└"+strings.Repeat("─", inner+2)+"┘")

	if len(lines) > h { // keep the way out visible
		if h >= 3 {
			lines = append(lines[:h-2], lines[len(lines)-2:]...)
		} else {
			lines = lines[:max(h, 0)]
		}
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
