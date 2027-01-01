package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
)

// hint is one key of the status bar and the word for what it does.
type hint struct{ key, word string }

// The fixed key hints of the status bar's modes; normal mode's come from the
// key table (see hintEntries).
var (
	editHints     = []hint{{"enter", "save"}, {"esc", "cancel"}, {"ctrl+e", "editor"}}
	createHints   = []hint{{"enter", "create"}, {"esc", "cancel"}, {"ctrl+e", "editor"}}
	goneEditHints = []hint{{"enter esc", "close"}}
	moveHints     = []hint{{"j k", "place"}, {"h l", "level"}, {"enter", "move"}, {"esc", "cancel"}, {"q", "quit"}}

	// A category has one level.
	moveCategoryHints = []hint{{"j k", "place"}, {"enter", "move"}, {"esc", "cancel"}, {"q", "quit"}}
)

// keysHint ends every normal-mode bar.
var keysHint = hint{"?", "keys"}

// hintSep is the gap between two hints, and between the badge and the hints.
const hintSep = "  "

// hintLine is hints as the bar draws them: each key in the Command style and
// its word plain, hintSep between them. With colour off it is plain text.
func hintLine(st render.Styles, hints []hint) string {
	parts := make([]string, len(hints))
	for i, h := range hints {
		parts[i] = st.Command(h.key) + " " + h.word
	}
	return strings.Join(parts, hintSep)
}

// badge names the mode on the left of the status bar: MOVE, EDIT, or what the
// tree shows (ALL for the closed tasks too, the filter) and the mark count, and
// nothing in normal mode without any (see drawBadge).
func (m *Model) badge() (string, int) {
	var text string
	style := m.styles().Mark
	switch {
	case m.mode == modeMove:
		text, style = "MOVE", m.styles().Progress
	case m.mode == modeEdit:
		text, style = "EDIT", m.styles().Review
	default:
		var parts []string
		if m.all {
			parts = append(parts, "ALL")
		}
		if m.filter.on() {
			parts = append(parts, m.filter.name())
		}
		if len(m.marked) > 0 {
			parts = append(parts, fmt.Sprintf("%d MARKED", len(m.marked)))
		}
		if len(parts) == 0 {
			return "", 0
		}
		text = strings.Join(parts, " · ")
	}
	return m.drawBadge(text, style)
}

// drawBadge is text as a badge and its display width: in reverse video and
// coloured with colour on, in brackets without it.
func (m *Model) drawBadge(text string, style func(string) string) (string, int) {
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
	st := m.styles()
	switch m.mode {
	case modeEdit:
		if m.edit != nil && m.edit.gone {
			// The row left the view: enter only closes the box now.
			return hintLine(st, goneEditHints)
		}
		if m.edit != nil && m.edit.create != nil {
			return hintLine(st, createHints)
		}
		return hintLine(st, editHints)
	case modeMove:
		if m.move != nil && m.move.cat != "" {
			return hintLine(st, moveCategoryHints)
		}
		return hintLine(st, moveHints)
	case modeKeys:
		return hintLine(st, keysHints)
	case modeOpen:
		if pickBoxed(m.treeHeight()) {
			return "" // the window has them
		}
		return hintLine(st, pickHints)
	}
	return fitHints(st, m.hintEntries(), w)
}

// hintEntries is the hint of each binding that acts at the cursor and has a
// hint, in rank order; while Shift is held, the hints of the capital keys.
func (m *Model) hintEntries() []hint {
	ctx := m.keyCtx()
	// With a stub among the targets (the marks, else the cursor's task) the
	// keys that write refuse, by the check refuseStubs makes.
	stub := stubAmong(m.targets()...) != nil
	table := hintTable()
	if m.shift {
		table = shiftHintTable()
	}
	var out []hint
	for _, b := range table {
		if b.when&ctx == 0 || (stub && !b.onStub) {
			continue
		}
		word := b.hint
		if m.shift {
			word = b.shiftHint
		}
		if h := word(m); h != "" {
			out = append(out, hint{b.show, h})
		}
	}
	return out
}

// fitHints draws entries and keysHint after them (see hintLine). Entries
// that do not fit in w cells are dropped from the end, whole; keysHint is cut
// only when w is narrower than it. Widths are display widths, so colour
// changes nothing of what fits.
func fitHints(st render.Styles, entries []hint, w int) string {
	for n := len(entries); n >= 0; n-- {
		s := hintLine(st, append(append([]hint{}, entries[:n]...), keysHint))
		if ansi.StringWidth(s) <= w {
			return s
		}
	}
	return ansi.Truncate(hintLine(st, []hint{keysHint}), w, "")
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
		out = m.overlay(out, m.keyWindowLines(m.width, len(out)))
	}
	if m.mode == modeOpen {
		out = m.overlay(out, m.pickLines(m.width, len(out)))
	}
	out = append(out, m.statusBar())
	return strings.Join(out, "\n")
}

// treeLines is the tree pane, treeHeight lines narrower than its width w. The
// last column stays empty because some terminals carry a full-width coloured
// row on the top edge into the padding above it, where the cursor row then
// looks two lines tall.
func (m *Model) treeLines(w int) []string {
	w = max(w-1, 0)
	th := m.treeHeight()
	out := make([]string, th)
	if len(m.lines) == 0 {
		switch {
		case th == 0:
		case m.creating():
			out[0] = m.createLine(gutterPlain, w)
		default:
			text := emptyBoard
			if m.filter.on() {
				text = noMatch
			}
			out[0] = m.styles().Count(ansi.Truncate(text, w, "…"))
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
		if m.lineMoving(m.lines[idx]) {
			out[i] = m.moverLine(idx, gutter, w)
		} else if m.mode == modeMove {
			out[i] = ansi.Truncate(gutter+ansi.Truncate(m.lines[idx].Text, rw, "…"), w, "")
		} else if m.edit != nil && m.edit.create == nil && idx == m.editLine() {
			out[i] = m.inlineRow(idx, gutter, w)
		} else if idx == m.cursor && !m.creating() {
			out[i] = m.cursorRow(idx, gutter, w)
		} else {
			out[i] = ansi.Truncate(gutter+ansi.Truncate(m.lines[idx].Text, rw, "…"), w, "")
		}
	}
	return out
}

// Gray letters in reverse video, where the background colour paints them. It is
// of the 256-colour palette: terminals differ in what they make of faint text
// in reverse video.
const (
	barGrayOn  = "\x1b[48;5;244m"
	barGrayOff = "\x1b[49m"
)

// cursorRow is the cursor's row, w cells wide, in reverse video. With colour on
// a box that previews a status is gray in it.
func (m *Model) cursorRow(idx int, gutter string, w int) string {
	rw := max(w-ansi.StringWidth(gutter), 0)
	cut := func(l render.Line) string {
		return pad(ansi.Truncate(gutter+ansi.Truncate(l.Text, rw, "…"), w, ""), w)
	}
	line := m.plain[idx]
	bar := ansi.Strip(cut(line)) // without what makes the box faint
	if line.Preview == 0 || !m.opts.Color {
		return reverseOn + bar + reverseOff
	}
	to := min(ansi.StringWidth(gutter)+line.TitleAt-1, w)
	from := min(to, ansi.StringWidth(gutter)+line.TitleAt-1-line.Preview)
	return reverseOn + ansi.Cut(bar, 0, from) +
		barGrayOn + ansi.Cut(bar, from, to) + barGrayOff +
		ansi.Cut(bar, to, w) + reverseOff
}

// statusBar is the bottom line: the key hints on the left, behind the tree's
// gutter so that they line up with the category headers, and statusRight
// right-aligned. When both do not fit the hints are cut first, then the
// right-hand text, so the line is never wider than the window.
func (m *Model) statusBar() string {
	right, rw := m.statusRight()
	left := max(m.width-len(gutterPlain), 0) // cells
	switch {
	case m.mode == modeConfirm && m.leaving != "":
		return m.behindGutter(ansi.Truncate(right, left, "…"))
	case m.mode == modeConfirm:
		return m.behindGutter(m.questionBar(left))
	case m.mode == modePrompt && m.msg != "":
		// A message from the prompt itself, such as an editor that would
		// not start, stands in for the prompt until the next key.
		return m.behindGutter(ansi.Truncate(right, left, "…"))
	case m.mode == modePrompt:
		return m.behindGutter(m.promptBar(left))
	case rw == 0:
		return m.behindGutter(m.statusLeft(left, ""))
	case rw >= m.width:
		return ansi.Truncate(right, m.width, "…")
	}
	hints := m.behindGutter(m.statusLeft(max(left-rw-2, 0), "…"))
	return pad(ansi.Truncate(hints, m.width-rw, ""), m.width-rw) + right
}

// behindGutter is s with the tree's gutter before it, cut to the window.
func (m *Model) behindGutter(s string) string {
	return ansi.Truncate(gutterPlain, m.width, "") + s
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
	hw := w - bw - len(hintSep)
	if hw <= 0 {
		return badge
	}
	if m.mode == modeNormal {
		return badge + hintSep + m.hintText(hw)
	}
	return badge + hintSep + ansi.Truncate(m.hintText(hw), hw, tail)
}

// pad fills s with spaces to display width w.
func pad(s string, w int) string {
	if n := w - ansi.StringWidth(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}
