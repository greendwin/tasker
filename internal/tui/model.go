// Package tui is tasker's full-screen, read-only view of the task tree. It is
// a Bubble Tea model over a Source, so every behaviour is testable against a
// hand-built board, with no repository and no terminal.
package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// Source is where the TUI reads its board. *app.App satisfies it.
type Source interface {
	// Board is the board as of the last load.
	Board() *task.Board
	// Reload rebuilds the board from storage.
	Reload() error
	// Changed delivers a value after the stored tasks change. A nil channel
	// means the source never changes.
	Changed() <-chan struct{}
}

// Options configures the TUI.
type Options struct {
	// Color turns the palette on, as it does for the CLI's output.
	Color bool
}

// emptyBoard is the line an empty tree shows: the wording tasker list uses.
const emptyBoard = "No tasks to show."

// Model is the TUI's state. Its zero size, before the first WindowSizeMsg,
// draws nothing.
type Model struct {
	src  Source
	opts Options

	width, height int

	// all is --all: closed tasks shown, pending markers open.
	all bool
	// folded names the categories whose rows are hidden. It is never nil,
	// which is what gives headers their disclosure glyph.
	folded map[string]bool

	// lines is the tree as drawn; plain is the same tree without colour, which
	// the cursor row is painted from.
	lines, plain []render.Line
	built        bool

	cursor, top int

	// detail is whether the detail panel is open; detailTop is its scroll
	// offset, reset whenever the cursor reaches another line (detailKey).
	detail    bool
	detailTop int
	detailKey lineKey

	// status is the right-hand side of the status bar.
	status string
}

// New builds the model over src, with the cursor on the first task row.
func New(src Source, o Options) *Model {
	m := &Model{src: src, opts: o, folded: map[string]bool{}}
	m.rebuild()
	return m
}

// Init waits for the first change to the stored tasks.
func (m *Model) Init() tea.Cmd { return waitForChange(m.src.Changed()) }

// Update handles one message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.scroll()
	case changedMsg:
		return m, m.reload()
	case tea.KeyPressMsg:
		return m, m.key(msg.String())
	}
	return m, nil
}

// View is the whole screen, in the alternate buffer.
func (m *Model) View() tea.View {
	v := tea.NewView(m.screen())
	v.AltScreen = true
	return v
}

// key applies one key press.
func (m *Model) key(k string) tea.Cmd {
	switch k {
	case "q", "ctrl+c":
		return tea.Quit
	case "up", "k":
		m.moveTo(m.cursor - 1)
	case "down", "j":
		m.moveTo(m.cursor + 1)
	case "home", "g":
		m.moveTo(0)
	case "end", "G":
		m.moveTo(len(m.lines) - 1)
	case "pgup":
		m.moveTo(m.cursor - max(m.treeHeight(), 1))
	case "pgdown":
		m.moveTo(m.cursor + max(m.treeHeight(), 1))
	case "enter":
		if l := m.cursorLine(); m.isHeader(l) {
			m.fold(l.Cat, !m.folded[l.Cat])
		} else if len(m.lines) > 0 {
			m.detail = true
		}
	case "tab":
		m.detail = !m.detail
	case "ctrl+d":
		m.scrollDetail(m.treeHeight() / 2)
	case "ctrl+u":
		m.scrollDetail(-m.treeHeight() / 2)
	case "left", "h":
		if l := m.cursorLine(); m.isHeader(l) {
			m.fold(l.Cat, true)
		}
	case "right", "l":
		if l := m.cursorLine(); m.isHeader(l) {
			m.fold(l.Cat, false)
		}
	case "a":
		m.all = !m.all
		m.rebuild()
	}
	return nil
}

func (m *Model) isHeader(l render.Line) bool { return len(m.lines) > 0 && l.TaskID == "" }

func (m *Model) fold(cat string, folded bool) {
	if folded {
		m.folded[cat] = true
	} else {
		delete(m.folded, cat)
	}
	m.rebuild()
}

// moveTo puts the cursor on line i, clamped to the tree.
func (m *Model) moveTo(i int) {
	m.cursor = clamp(i, 0, len(m.lines)-1)
	if k := keyOf(m.cursorLine()); k != m.detailKey {
		m.detailKey, m.detailTop = k, 0
	}
	m.scroll()
}

// cursorLine is the line under the cursor; the zero Line on an empty tree.
func (m *Model) cursorLine() render.Line {
	if m.cursor < 0 || m.cursor >= len(m.lines) {
		return render.Line{}
	}
	return m.lines[m.cursor]
}

func (m *Model) styles() render.Styles { return render.NewStyles(m.opts.Color) }

// lineKey identifies a line across rebuilds: its task, or its header's
// category.
type lineKey struct{ id, cat string }

func keyOf(l render.Line) lineKey { return lineKey{l.TaskID, l.Cat} }

// rebuild recomputes the lines from the board, all and folded. The cursor
// stays on the line with the same key; if that line is gone, on the same
// index, clamped. The first build puts it on the first task row.
func (m *Model) rebuild() {
	prev, had, old := keyOf(m.cursorLine()), len(m.lines) > 0, m.lines
	b := m.src.Board()
	m.lines = render.Lines(b, m.all, m.folded, render.Options{Color: m.opts.Color})
	m.plain = render.Lines(b, m.all, m.folded, render.Options{})

	switch {
	case !m.built:
		m.built = true
		m.cursor = 0
		for i, l := range m.lines {
			if l.TaskID != "" {
				m.cursor = i
				break
			}
		}
	case had && m.find(prev) >= 0:
		m.cursor = m.find(prev)
	case had:
		m.cursor = m.nearestSurvivor(old)
	}
	m.moveTo(m.cursor)
}

// nearestSurvivor is where the cursor goes when its line is gone: the line
// of old closest to the cursor, below first, that the new tree still has.
// With none left it keeps the old index, which moveTo clamps.
func (m *Model) nearestSurvivor(old []render.Line) int {
	for d := 1; d < len(old); d++ {
		for _, j := range []int{m.cursor + d, m.cursor - d} {
			if j >= 0 && j < len(old) {
				if i := m.find(keyOf(old[j])); i >= 0 {
					return i
				}
			}
		}
	}
	return m.cursor
}

func (m *Model) find(k lineKey) int {
	for i, l := range m.lines {
		if keyOf(l) == k {
			return i
		}
	}
	return -1
}

// treeHeight is the number of tree lines: the screen less the status bar.
func (m *Model) treeHeight() int { return max(m.height-1, 0) }

// scroll moves top so that the cursor is on screen.
func (m *Model) scroll() {
	th := m.treeHeight()
	if m.cursor < m.top {
		m.top = m.cursor
	}
	if th > 0 && m.cursor >= m.top+th {
		m.top = m.cursor - th + 1
	}
	m.top = max(m.top, 0)
}

func clamp(i, lo, hi int) int {
	if i > hi {
		i = hi
	}
	if i < lo {
		i = lo
	}
	return i
}
