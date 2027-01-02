package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
)

// separator divides the tree pane from the detail panel.
const separator = " │ "

// tabSpaces is what a tab in a description becomes in the panel.
const tabSpaces = "    "

// minSplitWidth is the narrowest window that shows the tree and the panel
// side by side; below it an open panel replaces the tree.
const minSplitWidth = 60

// layout is the tree pane's and the panel's widths while the panel is open.
// A paneW of 0 means the panel takes the whole width.
func (m *Model) layout() (paneW, panelW int) {
	if m.width < minSplitWidth {
		return 0, m.width
	}
	panelW = m.width * 2 / 5
	return m.width - panelW - ansi.StringWidth(separator), panelW
}

// detailText is what the panel shows, wrapped to width: the cursor task's
// detail, or the header line itself on a header.
func (m *Model) detailText(width int) []string {
	l := m.cursorLine()
	if len(m.lines) == 0 {
		return nil
	}
	if l.TaskID == "" {
		return []string{l.Text}
	}
	b := m.src.Board()
	t := b.Tasks[l.TaskID]
	if t == nil {
		return nil
	}
	text := strings.TrimRight(render.Detail(b, t, render.Options{Color: m.opts.Color, FileState: m.src.FileState, Width: width}), "\n")
	// The terminal renderer drops a tab, and width counts it as nothing.
	text = strings.ReplaceAll(text, "\t", tabSpaces)
	return wrapStyled(text, width)
}

// panelLines is the panel, treeHeight lines of exactly width columns.
func (m *Model) panelLines(width int) []string {
	text := m.detailText(width)
	th := m.treeHeight()
	m.detailTop = clamp(m.detailTop, 0, max(len(text)-th, 0))
	out := make([]string, th)
	for i := range out {
		line := ""
		if j := m.detailTop + i; j < len(text) {
			line = ansi.Truncate(text[j], width, "")
		}
		out[i] = pad(line, width)
	}
	return out
}

// scrollDetail moves the open panel by n lines, never past its last page.
func (m *Model) scrollDetail(n int) {
	if !m.detail {
		return
	}
	_, panelW := m.layout()
	text := m.detailText(panelW)
	m.detailTop = clamp(m.detailTop+n, 0, max(len(text)-m.treeHeight(), 0))
}
