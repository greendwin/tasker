package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
)

// hints is the left side of the status bar.
const hints = "space mark  s r d x o status  c C N new  e E edit  # cat  m move  J K order  tab detail  q quit"

// hintText is the status bar's left side: hints, prefixed with the mark count
// while marks exist.
func (m *Model) hintText() string {
	if n := len(m.marked); n > 0 {
		return fmt.Sprintf("%d marked  esc clear  ", n) + hints
	}
	return hints
}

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
	rw := max(w-len(gutterPlain), 0)
	rows := m.displayRows()
	for i := range out {
		if m.top+i >= len(rows) {
			continue
		}
		idx := rows[m.top+i]
		if idx < 0 {
			continue // the blank row between groups
		}
		gutter := gutterPlain
		if m.marked[m.lines[idx].TaskID] {
			gutter = gutterMarked
		}
		if idx == m.cursor {
			row := ansi.Truncate(gutter+ansi.Truncate(m.plain[idx].Text, rw, "…"), w, "")
			out[i] = reverseOn + pad(row, w) + reverseOff
		} else {
			out[i] = ansi.Truncate(gutter+ansi.Truncate(m.lines[idx].Text, rw, "…"), w, "")
		}
	}
	return out
}

// statusBar is the bottom line: the key hints on the left and statusRight
// right-aligned. When both do not fit the hints are cut first, then the
// right-hand text, so the line is never wider than the window.
func (m *Model) statusBar() string {
	if m.mode == modeConfirm {
		return ansi.Truncate(m.question, m.width, "…")
	}
	if m.mode == modePrompt {
		if m.msg != "" {
			// A message from the prompt itself, such as an editor that would
			// not start, stands in for the prompt until the next key.
			right, _ := m.statusRight()
			return ansi.Truncate(right, m.width, "…")
		}
		return m.promptBar()
	}
	right, rw := m.statusRight()
	hints := m.hintText()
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
