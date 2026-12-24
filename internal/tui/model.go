// Package tui is tasker's full-screen, interactive view of the task tree. It is
// a Bubble Tea model over a Source, which it reads and writes through, so every
// behaviour is testable against a hand-built board, with no repository and no
// terminal.
package tui

import (
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// Source is where the TUI reads and writes its board. *app.App satisfies it,
// through the adapter in internal/cli. Every write reloads the board before
// it returns.
type Source interface {
	// Board is the board as of the last load.
	Board() *task.Board
	// Reload rebuilds the board from storage.
	Reload() error
	// Changed delivers a value after the stored tasks change. A nil channel
	// means the source never changes.
	Changed() <-chan struct{}

	// Command runs fn as one user command: every write fn makes becomes one
	// board commit named by the summary fn returns, when fn succeeds. A
	// warning is something the run noticed that did not fail it.
	Command(fn func() (render.Summary, error)) (warning string, err error)

	// Create makes a task, as tasker new/add does. reclaimedFrom is the task
	// that lost an alias the new task took, or nil.
	Create(title, parentRef, description, cat string) (created, reclaimedFrom *task.Task, pulled []*task.Task, err error)
	// SetStatuses changes the status of refs in one plan, returning the
	// tasks it wrote, including those it pulled or carried along.
	SetStatuses(refs []string, s task.Status, force bool) ([]*task.Task, error)
	// Edit changes a title or description; nil leaves a field alone.
	Edit(ref string, title, description *string) (bool, error)
	// SetLabels adds and removes user labels on one task.
	SetLabels(ref string, add, remove []string) (bool, error)
	// CheckLabels refuses labels SetLabels would, without writing.
	CheckLabels(add, remove []string) error
	// AddComment appends a comment to a task.
	AddComment(ref, body string) error
	// NewCategory creates a category and returns it.
	NewCategory(name string) (*task.Category, error)
	// RenameCategory renames the category ref names.
	RenameCategory(ref, name string) (bool, error)
	// OrderCategories places refs after the anchor among the categories.
	OrderCategories(anchorRef string, refs []string) ([]*task.Category, error)
	// OrderCategoriesFront places refs before every other category.
	OrderCategoriesFront(refs []string) ([]*task.Category, error)
	// MoveToCategory makes a story a root in the category catRef names; empty ungroups it.
	MoveToCategory(ref, catRef string) (bool, error)
	// CheckMove refuses a move without making it.
	CheckMove(ref, parentRef string) error
	// Move reparents a task; an empty parentRef makes it a root.
	// pulled is the ancestors the move pulled back.
	Move(ref, parentRef string) (moved bool, pulled []*task.Task, err error)
	// Order places movedRefs after the anchor among their siblings.
	Order(anchorRef string, movedRefs []string) ([]*task.Task, error)
	// OrderFront places refs before every sibling.
	OrderFront(refs []string) ([]*task.Task, error)
}

// Options configures the TUI.
type Options struct {
	// Color turns the palette on, as it does for the CLI's output.
	Color bool
	// Editor is the editor argv from editor.Command; nil when it could not be
	// resolved, and EditorErr says why.
	Editor    []string
	EditorErr error
	// Warning, when set, is shown on the status bar as a warning when the
	// model is built, until the next key press.
	Warning string
	// Started, when set, is called once the program is up and about to draw
	// the board, so the caller knows the status bar showed the warnings.
	Started func()
}

// emptyBoard is the line an empty tree shows: the wording tasker list uses.
const emptyBoard = "No tasks to show."

// Model is the TUI's state. Its zero size, before the first WindowSizeMsg,
// draws nothing.
type Model struct {
	src  Source
	opts Options

	width, height int

	// all is A, --all: closed tasks shown, pending markers open.
	all bool
	// shown names the stories whose closed tasks a revealed; kept names the
	// tasks that had a row while open and keep it once closed. Both are
	// never nil and last for the session.
	shown, kept map[string]bool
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

	// marked holds the ids of the marked tasks. It is never nil, and every
	// rebuild prunes it to the tasks that have a line in the tree.
	marked map[string]bool

	// status is a reload error, shown on the right of the status bar until a
	// reload succeeds. msg is a transient message (warn style when msgWarn)
	// that the next key press clears; it shows in front of status.
	status  string
	msg     string
	msgWarn bool
	msgRank msgRank

	// mode says what keys mean. In modeConfirm the status row shows question
	// and a y runs pending; see confirm.
	mode     mode
	question string
	pending  func() tea.Cmd

	// prompt is the open line prompt, while mode is modePrompt.
	prompt *prompt
	// edit is the title or category name being edited in place, while mode
	// is modeEdit.
	edit *inlineEdit
	// move is the move-mode state, while mode is modeMove.
	move *moveState

	// exec runs a command with the terminal handed over to it. It is
	// tea.ExecProcess unless a test replaces it.
	exec func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd
}

// New builds the model over src, with the cursor on the first task row.
func New(src Source, o Options) *Model {
	m := &Model{src: src, opts: o, folded: map[string]bool{}, shown: map[string]bool{}, kept: map[string]bool{}, marked: map[string]bool{}, exec: tea.ExecProcess}
	m.rebuild()
	if o.Warning != "" {
		m.setStatus(o.Warning, true)
	}
	return m
}

// Init calls Options.Started and waits for the first change to the stored
// tasks. Bubble Tea calls it once, after the terminal is set up and before the
// first frame.
func (m *Model) Init() tea.Cmd {
	if m.opts.Started != nil {
		m.opts.Started()
	}
	return waitForChange(m.src.Changed())
}

// Update handles one message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.scroll()
	case changedMsg:
		return m, m.reload()
	case editedMsg:
		m.edited(msg)
	case tea.KeyPressMsg:
		if m.mode == modePrompt {
			m.clearMsg()
			return m, m.promptKey(msg)
		}
		if m.mode == modeEdit {
			m.clearMsg()
			return m, m.editKey(msg)
		}
		return m, m.key(msg.String())
	case tea.PasteMsg:
		switch m.mode {
		case modePrompt:
			m.prompt.line.insert(msg.Content)
			m.prompt.armed = false
		case modeEdit:
			m.edit.line.insert(msg.Content)
			m.edit.armed = false
		default:
			return m, nil
		}
		m.clearMsg()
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
	m.clearMsg()
	if m.mode == modeConfirm {
		return m.confirmKey(k)
	}
	if m.mode == modeMove {
		return m.moveKey(k)
	}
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
		m.moveTo(m.lineAtRow(m.displayRow(m.cursor)-max(m.treeHeight(), 1), false))
	case "pgdown":
		m.moveTo(m.lineAtRow(m.displayRow(m.cursor)+max(m.treeHeight(), 1), true))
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
	case "space":
		m.toggleMark()
		m.moveTo(m.cursor + 1)
	case "esc":
		clear(m.marked)
	case "s":
		m.applyStatus(task.StatusInProgress)
	case "r":
		m.applyStatus(task.StatusInReview)
	case "d":
		m.applyStatus(task.StatusDone)
	case "x":
		m.applyStatus(task.StatusCancelled)
	case "o":
		m.applyStatus(task.StatusPending)
	case "c":
		m.create(false)
	case "C":
		m.create(true)
	case "N":
		m.newCategory()
	case "e":
		m.startEdit(m.cursorLine())
	case "E":
		return m.editTask()
	case "t":
		m.toggleTodo()
	case "L":
		m.editLabels()
	case "n":
		return m.addComment()
	case "#":
		m.setCategory()
	case "m":
		m.startMove()
	case "M":
		m.reparent()
	case "J":
		m.reorder(true)
	case "K":
		m.reorder(false)
	case "a":
		m.toggleShown(m.cursorLine())
	case "A":
		m.toggleAll()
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

// rebuild recomputes the lines from the board and the visibility choices. The cursor
// stays on the line with the same key; if that line is gone, on the same
// index, clamped. The first build puts it on the first task row.
func (m *Model) rebuild() {
	prev, had, old := keyOf(m.cursorLine()), len(m.lines) > 0, m.lines
	var place movePlace
	if m.move != nil {
		place = m.placeBeforeRebuild()
	}
	b := m.src.Board()
	v := render.Visibility{All: m.all, Folded: m.folded, Shown: m.shown, Kept: m.kept}
	m.lines = render.Lines(b, v, render.Options{Color: m.opts.Color})
	m.plain = render.Lines(b, v, render.Options{})
	m.recordKept()
	m.pruneMarks()
	m.dropVanishedEdit()
	if m.move != nil {
		m.replaceAfterRebuild(place)
	}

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

// displayRows maps each row of the tree pane to the index of its line, or -1
// for the blank row that precedes every header but the first. Blank rows are
// drawn only; they are not lines, so the cursor never stops on one.
func (m *Model) displayRows() []int {
	rows := make([]int, 0, len(m.lines)*2+1)
	gap := -1
	if m.move != nil {
		gap = m.move.gap
	}
	for i, l := range m.lines {
		if i == gap {
			rows = append(rows, placeholderRow)
		}
		if i > 0 && m.isHeader(l) {
			rows = append(rows, -1)
		}
		rows = append(rows, i)
	}
	if gap == len(m.lines) {
		rows = append(rows, placeholderRow)
	}
	return rows
}

// displayRow is the pane row that line i is drawn on.
func (m *Model) displayRow(i int) int {
	for r, idx := range m.displayRows() {
		if idx == i {
			return r
		}
	}
	return 0
}

// lineAtRow is the line drawn on display row r, clamped to the tree. A blank
// row has no line: it resolves to the line after it going down, the one
// before it going up.
func (m *Model) lineAtRow(r int, down bool) int {
	rows := m.displayRows()
	if len(rows) == 0 {
		return 0
	}
	r = clamp(r, 0, len(rows)-1)
	if down {
		for r+1 < len(rows) && rows[r] < 0 {
			r++
		}
	}
	for r > 0 && rows[r] < 0 {
		r--
	}
	for r+1 < len(rows) && rows[r] < 0 {
		r++
	}
	return max(rows[r], 0)
}

// scroll moves top, a display row, so that the cursor is on screen, or in
// move mode the placeholder.
func (m *Model) scroll() {
	th := m.treeHeight()
	row := m.displayRow(m.cursor)
	if m.move != nil {
		row = m.displayRow(placeholderRow)
	}
	if row < m.top {
		m.top = row
	}
	if th > 0 && row >= m.top+th {
		m.top = row - th + 1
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
