package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
)

// hints is the left side of the status bar.
const hints = "↑↓ move  ←→ fold  tab detail  a all  q quit"

// Reverse video on and off: the cursor row. It is not a colour, so it shows
// with colour disabled too.
const (
	reverseOn  = "\x1b[7m"
	reverseOff = "\x1b[27m"
)

// screen is the whole screen: height lines, none wider than width. It is
// empty before the first WindowSizeMsg.
func (m *Model) screen() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	var out []string
	switch paneW, panelW := m.layout(); {
	case !m.detail:
		out = m.treeLines(m.width)
	case paneW == 0:
		out = m.panelLines(panelW)
	default:
		tree, panel := m.treeLines(paneW), m.panelLines(panelW)
		for i := range tree {
			tree[i] = pad(tree[i], paneW) + separator + panel[i]
		}
		out = tree
	}
	out = append(out, m.statusBar())
	return strings.Join(out, "\n")
}

// treeLines is the tree pane, treeHeight lines of width w at most.
func (m *Model) treeLines(w int) []string {
	th := m.treeHeight()
	out := make([]string, th)
	if len(m.lines) == 0 {
		if th > 0 {
			out[0] = render.NewStyles(m.opts.Color).Count(ansi.Truncate(emptyBoard, w, "…"))
		}
		return out
	}
	for i := range out {
		idx := m.top + i
		switch {
		case idx >= len(m.lines):
		case idx == m.cursor:
			out[i] = reverseOn + pad(ansi.Truncate(m.plain[idx].Text, w, "…"), w) + reverseOff
		default:
			out[i] = ansi.Truncate(m.lines[idx].Text, w, "…")
		}
	}
	return out
}

// statusBar is the bottom line: the key hints on the left and statusRight
// right-aligned. When both do not fit the hints are cut first, then the
// right-hand text, so the line is never wider than the window.
func (m *Model) statusBar() string {
	right, rw := m.statusRight()
	if rw == 0 {
		return ansi.Truncate(hints, m.width, "")
	}
	if rw >= m.width {
		return ansi.Truncate(right, m.width, "…")
	}
	left := ansi.Truncate(hints, max(m.width-rw-2, 0), "…")
	return pad(left, m.width-rw) + right
}

// pad fills s with spaces to display width w.
func pad(s string, w int) string {
	if n := w - ansi.StringWidth(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}
