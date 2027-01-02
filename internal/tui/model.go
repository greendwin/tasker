// Package tui is tasker's full-screen, interactive view of the task tree. It is
// a Bubble Tea model over a Source, which it reads and writes through, so every
// behaviour is testable against a hand-built board, with no repository and no
// terminal.
package tui

import (
	"os/exec"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/attachment"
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

	// LastStep is what the last Command wrote, also when its fn failed; it has
	// no Commits when nothing was written.
	LastStep() task.Step
	// Revert takes back what step wrote, inside a Command. It never returns
	// nil: what landed is there next to an error too, and after an
	// ErrReadBack it is complete. It refuses to cancel a new task over more
	// than over open subtasks, with a *task.OpenSubtasksError and before any
	// write.
	Revert(step task.Step, over int) (*task.Reverted, error)

	// Create makes a task, as tasker new/add does. pulled is the ancestors that
	// were closed or in review and went back to match.
	Create(title, parentRef, description, cat string) (created *task.Task, pulled []*task.Task, err error)
	// SetStatuses changes the status of refs in one plan, returning the
	// tasks it wrote, including those it pulled or carried along.
	SetStatuses(refs []string, s task.Status, force bool) ([]*task.Task, error)
	// SetStatusesOver is SetStatuses with force, but it refuses to carry along
	// a subtask that is not in shown, with task.ErrMoreSubtasks and before any
	// write.
	SetStatusesOver(refs []string, s task.Status, shown []string) ([]*task.Task, error)
	// Edit changes a title or description; nil leaves a field alone.
	Edit(ref string, title, description *string) (bool, error)
	// SetLabels adds and removes user labels on one task.
	SetLabels(ref string, add, remove []string) (bool, error)
	// CheckLabels refuses labels SetLabels would, without writing.
	CheckLabels(add, remove []string) error
	// AddComment appends a comment to a task.
	AddComment(ref, body string) error
	// AttachFiles puts files on a task, in one write, and returns their
	// records. Records with an error mean that the files are on the task and
	// something after that failed.
	AttachFiles(ref string, files []attachment.Prepared) ([]task.File, error)
	// Files is the files of a task, all without numbers, and those that
	// are not here.
	Files(ref string, numbers []int) ([]task.FileContent, []task.MissingFile, error)
	// FileState is where a file stands. Which files are held here is
	// remembered until Reload or RefreshFiles.
	FileState(f task.File) task.FileState
	// RefreshFiles forgets which files are held here.
	RefreshFiles()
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
	// Version is the running tasker's version, shown on the key window's
	// bottom edge; empty leaves the edge plain.
	Version string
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
	// Sync runs one sync and says how it ended; nil switches syncing off. It
	// is called outside the update loop, one call at a time, and may still be
	// running, or only start, after the program has ended.
	Sync func() SyncResult
	// Unsynced counts what has not been sent and names the remote; "", 0 when
	// there is nothing to say. nil shows no count. It is called as Sync is.
	Unsynced func() (remote string, n int)
	// NewVersion is the newer version of tasker known to be released, "" when
	// none is; nil shows none. It is asked at the start and after each sync,
	// and called as Sync is.
	NewVersion func() string
	// ReadClipboard is the files or the image in the clipboard, ready to
	// attach; nil switches attaching off. It is called outside the update
	// loop, one call at a time, and may still be running after the program has
	// ended.
	ReadClipboard func() ([]attachment.Prepared, error)
	// ReadPasted is the files a paste names, ready to attach; nil, nil when the
	// paste is not files, desktop.ErrNotHere when it is paths of files that this
	// machine does not have. nil leaves every paste as text. It is called as
	// ReadClipboard is, and may run beside it.
	ReadPasted func(text string) ([]attachment.Prepared, error)
	// OpenImages shows images in the system's viewer; nil switches that off. It
	// is called as ReadClipboard is.
	OpenImages func(files []task.FileContent) error
}

// emptyBoard is the line an empty tree shows: the wording tasker list uses.
const emptyBoard = "No tasks to show."

// Model is the TUI's state. Its zero size, before the first WindowSizeMsg,
// draws nothing.
type Model struct {
	src  Source
	opts Options

	width, height int

	// notch is the last notch of the wheel that counted.
	notch notch
	// quitting is set once the user asked to quit; see Run.
	quitting bool
	// leaving is what the bar said to a quit while files were read, "" once
	// that no longer holds: the next quit then asks again.
	leaving string

	// all is A, --all: closed tasks shown, pending markers open.
	all bool
	// shown names the stories whose closed tasks a revealed; kept names the
	// tasks that had a row while open and keep it once closed, until a or A
	// hides closed tasks. Both are never nil and last for the session.
	shown, kept map[string]bool
	// folded names the categories whose rows are hidden. It is never nil,
	// which is what gives headers their disclosure glyph.
	folded map[string]bool

	// filter narrows the tree; it lasts until it is cleared.
	filter filter
	// places is where the cursor was when each view was last left.
	places map[filterView]place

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
	// marking is the shift+↓ or shift+↑ run under way.
	marking markRun

	// status is a reload error, shown on the right of the status bar until a
	// reload succeeds. msg is a transient message (warn style when msgWarn)
	// that the next key press clears; it shows in front of status.
	status  string
	msg     string
	msgWarn bool
	msgRank msgRank

	// mode says what keys mean. In modeConfirm the status row shows question,
	// which is nil in the other modes.
	mode     mode
	question *question
	resting  resting

	// shift is whether Shift is held, as far as the terminal reports it: the
	// status bar then hints the capital keys. It is only set in normal mode.
	shift bool
	// textless is whether the terminal said it can report every key but not
	// the text a key types. Capitals would then come as small letters.
	textless bool

	// prompt is the open line prompt, while mode is modePrompt.
	prompt *prompt
	// edit is the title or category name being edited in place, while mode
	// is modeEdit.
	edit *inlineEdit
	// pick is the window of modeOpen, while mode is that.
	pick *pick
	// move is the move-mode state, while mode is modeMove.
	move *moveState

	// undos and redos are the steps u and U revert next, the newest last. They
	// last for the session.
	undos, redos []undoStep
	// commented is whether a comment was added since the newest step: u passes
	// over it and says so.
	commented bool

	// sync is the sync in the background and what the bar says about it.
	sync syncState
	// files is the reading and opening of files in the background.
	files fileWork
	// spin counts the steps of the spinner of both; the program's model turns
	// it (see background.animate).
	spin int
	// late is the finished work held while a question is open (see handle).
	late []tea.Msg
	// newVersion is the last answer of Options.NewVersion.
	newVersion string

	// now is time.Now unless a test replaces it.
	now func() time.Time

	// tick is tea.Tick unless a test replaces it.
	tick func(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd

	// exec runs a command with the terminal handed over to it. It is
	// tea.ExecProcess unless a test replaces it.
	exec func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd
}

// New builds the model over src, with the cursor on the first task row.
func New(src Source, o Options) *Model {
	m := &Model{src: src, opts: o, folded: map[string]bool{}, shown: map[string]bool{}, kept: map[string]bool{}, marked: map[string]bool{}, exec: tea.ExecProcess, now: time.Now, tick: tea.Tick}
	m.rebuild()
	if o.Warning != "" {
		m.setStatus(o.Warning, true)
	}
	return m
}

// Init calls Options.Started, waits for the first change to the stored tasks
// counts what is unsynced and asks for a newer version. Bubble Tea calls it
// once, after the terminal is set up and before the first frame.
func (m *Model) Init() tea.Cmd {
	if m.opts.Started != nil {
		m.opts.Started()
	}
	return tea.Batch(waitForChange(m.src.Changed()), m.requestCount(), m.askNewVersion())
}

// Update handles one message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.handle(msg)
	m.hideSynced()
	if m.mode != modeNormal {
		// The release will not be reported there (see View).
		m.shift = false
	}
	if m.sync.wrote {
		m.sync.wrote = false
		cmd = tea.Batch(cmd, m.requestCount())
	}
	m.settleResult()
	if wake := m.wake(); wake != nil {
		cmd = tea.Batch(cmd, wake)
	}
	return m, cmd
}

// handle is update, except that work which ends by writing the board waits while
// a question is open: its write would be the newest step to undo and leave
// nothing to redo, so the answer would act on another step than the question
// named. It is done once the question has closed, or before the program ends by
// a quit. A signal (SIGTERM, SIGINT) ends it at once: what waits here is lost,
// like the files held on a row and the text in an open editor.
func (m *Model) handle(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	if m.mode == modeConfirm && writesLate(msg) {
		m.late = append(m.late, msg)
		m.stay()
	} else {
		cmd = m.update(msg)
	}
	for len(m.late) > 0 && (m.mode != modeConfirm || m.quitting) {
		next := m.late[0]
		m.late = m.late[1:]
		cmd = tea.Batch(cmd, m.update(next))
	}
	return cmd
}

// writesLate reports whether msg may write the board though no key was pressed.
func writesLate(msg tea.Msg) bool {
	switch msg.(type) {
	case clipboardMsg, pastedMsg, editedMsg:
		return true
	}
	return false
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.scroll()
	case changedMsg:
		return m.reload()
	case editedMsg:
		m.edited(msg)
	case syncedMsg:
		return m.synced(msg.result)
	case unsyncedMsg:
		return m.counted(msg)
	case clipboardMsg:
		return m.clipboardRead(msg)
	case pastedMsg:
		return m.pasteRead(msg)
	case openedMsg:
		m.filesOpened(msg)
	case newVersionMsg:
		m.newVersion = string(msg)
	case tea.KeyboardEnhancementsMsg:
		// The terminal answers for the mode it was asked in, so what it lacks
		// in normal mode is kept.
		if msg.SupportsAllKeysAsEscapeCodes() && !msg.SupportsAssociatedText() {
			m.textless, m.shift = true, false
		}
	case tea.KeyReleaseMsg:
		if isShift(msg.Code) {
			m.shift = false
		}
	case tea.KeyPressMsg:
		if bareModifier(msg.Code) {
			if isShift(msg.Code) {
				m.shift = true
			}
			return nil
		}
		if msg.Mod&tea.ModShift == 0 {
			// A release that never came, as when the window lost focus. The
			// reverse does not hold: every terminal sends ModShift with a
			// capital, and most never report the release.
			m.shift = false
		}
		if k := msg.String(); k != "q" && k != "ctrl+c" {
			m.leaving = ""
		}
		m.dropResult()
		if m.mode == modePrompt {
			m.clearMsg()
			return m.promptKey(msg)
		}
		if m.mode == modeEdit {
			m.clearMsg()
			return m.editKey(msg)
		}
		return m.key(msg.String())
	case tea.MouseWheelMsg:
		return m.wheel(msg)
	case tea.PasteMsg:
		m.stay()
		switch m.mode {
		case modePrompt:
			p := m.prompt
			p.armed, p.cycle = false, nil
			p.edit(func() { p.line.insert(msg.Content) })
			m.clearMsg()
		case modeEdit:
			return m.pasteInEdit(msg.Content)
		case modeNormal:
			return m.pasteOnTask(msg.Content)
		}
	}
	return nil
}

func isShift(code rune) bool { return code == tea.KeyLeftShift || code == tea.KeyRightShift }

// bareModifier reports whether code is a modifier or lock key pressed alone.
// Terminals report those only while View asks for every key; none is a key of
// the TUI.
func bareModifier(code rune) bool {
	switch code {
	case tea.KeyLeftShift, tea.KeyRightShift, tea.KeyLeftAlt, tea.KeyRightAlt,
		tea.KeyLeftCtrl, tea.KeyRightCtrl, tea.KeyLeftSuper, tea.KeyRightSuper,
		tea.KeyLeftHyper, tea.KeyRightHyper, tea.KeyLeftMeta, tea.KeyRightMeta,
		tea.KeyIsoLevel3Shift, tea.KeyIsoLevel5Shift,
		tea.KeyCapsLock, tea.KeyNumLock, tea.KeyScrollLock:
		return true
	}
	return false
}

// View is the whole screen, in the alternate buffer. In normal mode it asks
// for every key press and release, so that Shift alone is seen; a terminal
// without the kitty keyboard protocol ignores that, and one that has no text
// for the keys is not asked. Alternate keys are not asked for: with them a
// ctrl+ key is named by the US layout.
//
// It asks for the mouse in every mode: a terminal that is not asked turns each
// notch of the wheel into three arrow keys, which look like typed ones.
func (m *Model) View() tea.View {
	v := tea.NewView(m.screen())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if m.mode == modeNormal && !m.textless {
		v.KeyboardEnhancements = tea.KeyboardEnhancements{
			ReportEventTypes:           true,
			ReportAllKeysAsEscapeCodes: true,
			ReportAssociatedText:       true,
		}
	}
	return v
}

// quit ends the TUI because the user asked to. While files are still read, which
// would be lost, the first time only says so.
func (m *Model) quit() tea.Cmd {
	if text := m.unreadFiles(); text != "" && m.leaving == "" {
		m.leaving = text
		m.setStatus(text, true)
		return nil
	}
	m.quitting = true
	return tea.Quit
}

// key applies one key press.
func (m *Model) key(k string) tea.Cmd {
	if m.rests(k) {
		return nil
	}
	m.clearMsg()
	if !marksRows(k) {
		m.marking = markRun{}
	}
	if m.mode == modeKeys {
		switch k {
		case "esc", "?", "q":
			m.mode, m.leaving = modeNormal, ""
		case "ctrl+c":
			return m.quit()
		}
		return nil
	}
	if m.mode == modeOpen {
		return m.pickKey(k)
	}
	if m.mode == modeConfirm {
		return m.confirmKey(k)
	}
	if m.mode == modeMove {
		return m.moveKey(k)
	}
	if k == "shift+space" {
		k = "space" // as terminals that do not report every key send it
	}
	if b := m.bindingFor(k, m.keyCtx()); b != nil {
		return b.run(m, k)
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

// foldKey is h and l on a header.
func (m *Model) foldKey(folded bool) {
	if m.filter.on() {
		m.setStatus(filterOpensFolds, false)
		return
	}
	m.fold(m.cursorLine().Cat, folded)
}

// headerStep is the line of the previous (-1) or next (+1) header from the
// cursor, or the cursor when there is none.
func (m *Model) headerStep(dir int) int {
	for i := m.cursor + dir; i >= 0 && i < len(m.lines); i += dir {
		if m.isHeader(m.lines[i]) {
			return i
		}
	}
	return m.cursor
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

// visibility is what the tree shows, narrowed to what match accepts.
func (m *Model) visibility(match func(*task.Task) bool) render.Visibility {
	v := render.Visibility{All: m.all, TUI: true, Folded: m.folded, Shown: m.shown, Kept: m.kept, Match: match}
	if m.question != nil {
		v.As = m.question.as
	}
	return v
}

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
	m.lookAgain(b)
	v := m.visibility(m.filterMatch())
	m.lines = render.Lines(b, v, render.Options{Color: m.opts.Color})
	m.plain = render.Lines(b, v, render.Options{})
	m.recordKept()
	m.recordMatches()
	m.pruneMarks()
	m.dropVanishedEdit()
	if m.move != nil {
		m.replaceAfterRebuild(place)
	}
	if m.move != nil {
		m.noteKeeps()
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
	case m.filter.on():
		m.cursor = max(m.firstMatch(), 0)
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

// createRow stands in displayRows for the row a create is typed on.
const createRow = -3

// creating reports whether a create row is open and has a place in the tree.
func (m *Model) creating() bool {
	return m.edit != nil && m.edit.create != nil && !m.edit.gone
}

// displayRows maps each row of the tree pane to the index of its line, or -1
// for the blank row that precedes every header but the first. Blank rows are
// drawn only; they are not lines, so the cursor never stops on one. The move
// placeholder and the create row are drawn rows too.
func (m *Model) displayRows() []int {
	rows := make([]int, 0, len(m.lines)*2+2)
	gap := -1
	if m.move != nil {
		gap = m.move.gap
	}
	after := -2
	if m.creating() {
		after = m.createAfter()
	}
	if after == -1 && len(m.lines) == 0 {
		rows = append(rows, createRow)
	}
	// A category's placeholder stands between two categories, with a blank row
	// on either side, as a header.
	group := m.move != nil && m.move.cat != ""
	for i, l := range m.lines {
		if i == gap {
			if group && i > 0 {
				rows = append(rows, -1)
			}
			rows = append(rows, placeholderRow)
			if group && i == 0 {
				rows = append(rows, -1)
			}
		}
		if i > 0 && m.isHeader(l) {
			rows = append(rows, -1)
		}
		rows = append(rows, i)
		if i == after {
			rows = append(rows, createRow)
		}
	}
	if gap == len(m.lines) {
		if group {
			rows = append(rows, -1)
		}
		rows = append(rows, placeholderRow)
	}
	return rows
}

// displayRow is the pane row that line i is drawn on, or -1 if it is not
// drawn.
func (m *Model) displayRow(i int) int {
	for r, idx := range m.displayRows() {
		if idx == i {
			return r
		}
	}
	return -1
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
// move mode the placeholder, and no row of the tree is left off while there
// is room for it.
func (m *Model) scroll() {
	th := m.treeHeight()
	row := m.displayRow(m.cursor)
	if m.move != nil {
		row = m.displayRow(placeholderRow)
	}
	if m.creating() {
		row = m.displayRow(createRow)
	}
	if row < 0 {
		return
	}
	if row < m.top {
		m.top = row
	}
	if th > 0 && row >= m.top+th {
		m.top = row - th + 1
	}
	m.top = max(min(m.top, len(m.displayRows())-th), 0)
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
