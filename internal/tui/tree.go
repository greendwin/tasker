package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
)

// The fixed key hints of the status bar's modes; normal mode's come from the
// key table (see hintText).
const (
	editHints     = "  enter save  esc cancel  ctrl+e editor"
	createHints   = "  enter create  esc cancel  ctrl+e editor"
	goneEditHints = "  enter esc close"
	moveHints     = "  j k place  h l level  enter move  esc cancel  q quit"
)

// keysHint ends every normal-mode bar.
const keysHint = "? keys"

// badge names the mode on the left of the status bar: MOVE, EDIT, or the
// mark count, and nothing in normal mode without marks. It is in reverse
// video and coloured with colour on, in brackets without it. width is its
// display width.
func (m *Model) badge() (string, int) {
	var text string
	style := m.styles().Mark
	switch {
	case m.mode == modeMove:
		text, style = "MOVE", m.styles().Progress
	case m.mode == modeEdit:
		text, style = "EDIT", m.styles().Review
	case len(m.marked) > 0:
		text = fmt.Sprintf("%d MARKED", len(m.marked))
	default:
		return "", 0
	}
	if !m.opts.Color {
		s := "[" + text + "]"
		return s, ansi.StringWidth(s)
	}
	return reverseOn + style(" "+text+" ") + reverseOff, ansi.StringWidth(text) + 2
}

// hintText is the status bar's left side after the badge: the fixed hints of
// the mode, or, in normal mode, the hints of the key table at the cursor cut
// to w cells (see fitHints).
func (m *Model) hintText(w int) string {
	switch m.mode {
	case modeEdit:
		if m.edit != nil && m.edit.gone {
			// The row left the view: enter only closes the box now.
			return goneEditHints
		}
		if m.edit != nil && m.edit.create != nil {
			return createHints
		}
		return editHints
	case modeMove:
		return moveHints
	case modeKeys:
		return keysHints
	}
	return fitHints(m.hintEntries(), w)
}

// hintEntries is "key word" for each binding that acts at the cursor and has
// a hint, in rank order.
func (m *Model) hintEntries() []string {
	ctx := m.keyCtx()
	// With a stub among the targets (the marks, else the cursor's task) the
	// keys that write refuse, by the check refuseStubs makes; only marking
	// and clearing the marks still act.
	stub := stubAmong(m.targets()...) != nil
	var bs []*binding
	table := keyTable()
	for i := range table {
		b := &table[i]
		if b.hint != nil && b.when&ctx != 0 && (!stub || b.show == "space" || b.show == "esc") {
			bs = append(bs, b)
		}
	}
	sort.SliceStable(bs, func(i, j int) bool { return bs[i].rank < bs[j].rank })
	var out []string
	for _, b := range bs {
		if h := b.hint(m); h != "" {
			out = append(out, b.show+" "+h)
		}
	}
	return out
}

// fitHints joins entries with two spaces and ends them in keysHint. Entries
// that do not fit in w cells are dropped from the end, whole; keysHint is cut
// only when w is narrower than it.
func fitHints(entries []string, w int) string {
	for n := len(entries); n >= 0; n-- {
		s := strings.Join(append(append([]string{}, entries[:n]...), keysHint), "  ")
		if ansi.StringWidth(s) <= w {
			return s
		}
	}
	return ansi.Truncate(keysHint, w, "")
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
	if m.mode == modeKeys {
		out = m.overlayKeyWindow(out)
	}
	out = append(out, m.statusBar())
	return strings.Join(out, "\n")
}

// treeLines is the tree pane, treeHeight lines of width w at most.
func (m *Model) treeLines(w int) []string {
	th := m.treeHeight()
	out := make([]string, th)
	if len(m.lines) == 0 {
		switch {
		case th == 0:
		case m.creating():
			out[0] = m.createLine(gutterPlain, w)
		default:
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
		if idx == placeholderRow {
			out[i] = m.placeholderLine(gutterPlain, w)
			continue
		}
		if idx == createRow {
			out[i] = m.createLine(gutterPlain, w)
			continue
		}
		if idx < 0 {
			continue // the blank row between groups
		}
		gutter := gutterPlain
		if m.marked[m.lines[idx].TaskID] {
			gutter = gutterMarked
		}
		if id := m.lines[idx].TaskID; id != "" && m.moving(id) {
			out[i] = m.moverLine(idx, gutter, w)
		} else if m.mode == modeMove {
			out[i] = ansi.Truncate(gutter+ansi.Truncate(m.lines[idx].Text, rw, "…"), w, "")
		} else if m.edit != nil && m.edit.create == nil && idx == m.editLine() {
			out[i] = m.inlineRow(idx, gutter, w)
		} else if idx == m.cursor && !m.creating() {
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
	if rw == 0 {
		return m.statusLeft(m.width, "")
	}
	if rw >= m.width {
		return ansi.Truncate(right, m.width, "…")
	}
	return pad(m.statusLeft(max(m.width-rw-2, 0), "…"), m.width-rw) + right
}

// statusLeft is the badge and the hints cut to w cells. The badge is kept
// first; in normal mode the hints drop whole entries, in the other modes they
// are cut with tail.
func (m *Model) statusLeft(w int, tail string) string {
	badge, bw := m.badge()
	if bw == 0 {
		if m.mode == modeNormal {
			return m.hintText(w)
		}
		return ansi.Truncate(m.hintText(w), w, tail)
	}
	if bw >= w {
		return ansi.Truncate(badge, w, "")
	}
	if m.mode == modeNormal {
		if w-bw-2 <= 0 {
			return badge
		}
		return badge + "  " + m.hintText(w-bw-2)
	}
	return badge + ansi.Truncate(m.hintText(w-bw), w-bw, tail)
}

// pad fills s with spaces to display width w.
func pad(s string, w int) string {
	if n := w - ansi.StringWidth(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}
