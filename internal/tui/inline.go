package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/editor"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// inlineEdit is a title, or a category name, being edited on its own row,
// or the title of a task being created on an empty row of its own. Exactly
// one of id (a task), cat (a category header) and create is set; a create
// opens with an empty orig.
type inlineEdit struct {
	id, cat string
	create  *newRow
	line    lineEdit
	orig    string
	// gone is set when the row left the view: the mode stays, swallowing
	// keys, until enter or esc, so typing meant for the box never acts on
	// the row that took its place.
	gone bool
	// armed is set by the first esc over changed text; the next esc
	// discards it.
	armed bool

	// held is the files that go on the new task.
	held []attachment.Prepared
	// then is enter or ctrl+e, pressed while something for this row was still
	// being read: it acts once that is done, "" for none.
	then string
	// before is the line at the first paste that is still being looked at, and
	// steps is all that was done to it since. Typing shows at once, and is done
	// over behind the paste when that turns out to be text.
	before lineEdit
	steps  []*editStep
}

// editStep is a key press or a paste on the edited line. A paste has no key; it
// is open while it may still be the path of a file.
type editStep struct {
	key, text string
	open      bool
}

func (s *editStep) apply(l *lineEdit) {
	if !s.open && (s.key == "" || !l.key(s.key)) {
		l.insert(s.text)
	}
}

// do applies a step to the line.
func (e *inlineEdit) do(s *editStep) {
	if s.open && len(e.steps) == 0 {
		e.before = e.line
	}
	if s.open || len(e.steps) > 0 {
		e.steps = append(e.steps, s)
	}
	s.apply(&e.line)
}

// settle closes the open paste s: it is text to insert, or nothing.
func (e *inlineEdit) settle(s *editStep, isText bool) {
	s.open = false
	if !isText {
		s.text = ""
	}
	e.line = e.before
	open := false
	for _, s := range e.steps {
		s.apply(&e.line)
		open = open || s.open
	}
	if !open {
		e.steps = nil
	}
}

// newRow is where a create row's task will be made: under parentID, or, as
// a story, in cat ("" for uncategorised).
type newRow struct{ parentID, cat string }

const (
	emptyTitle   = "a task title cannot be empty"
	taskLeft     = "nothing saved: the task left the view"
	categoryLeft = "nothing saved: the category left the view"
	createLeft   = "nothing created: the parent left the view"
	createEmpty  = "nothing created: the title was empty"
	// A story's create row has no parent; what leaves is its group.
	createCategoryLeft      = "nothing created: the category left the view"
	createUncategorizedLeft = "nothing created: (uncategorized) left the view"
)

// startEdit opens the edit box on l: a task's title, or a category's name on
// its header. Stubs and the groups that are not categories are refused, as
// the prompts refused them.
func (m *Model) startEdit(l render.Line) {
	e := &inlineEdit{}
	if m.isHeader(l) {
		if msg := notACategoryMsg(l.Cat); msg != "" {
			m.setStatus(msg, true)
			return
		}
		c := m.src.Board().CategoryByID[l.Cat]
		if c == nil {
			return
		}
		e.cat, e.orig = c.ID, c.Name
	} else {
		t := m.src.Board().Tasks[l.TaskID]
		if t == nil || m.refuseStubs(t) {
			return
		}
		e.id, e.orig = t.ID, t.Title
	}
	e.line = newLineEdit(e.orig)
	m.mode, m.edit = modeEdit, e
}

// closeEdit returns to normal keys, with the cursor back in view: a create
// row may have scrolled it off.
func (m *Model) closeEdit() {
	m.mode, m.edit = modeNormal, nil
	m.scroll()
}

// editLine is the index of the line being edited, or -1 when it has left
// the view. For a create it is the line the create row follows, or -1 when
// its parent or header left the view; on the empty tree, where the row is
// drawn first, an uncategorised create is at 0.
func (m *Model) editLine() int {
	if m.edit == nil {
		return -1
	}
	if c := m.edit.create; c != nil {
		if len(m.lines) == 0 && c.parentID == "" && c.cat == "" {
			return 0
		}
		return m.createAfter()
	}
	if m.edit.id != "" {
		return m.lineOf(m.edit.id)
	}
	return m.find(lineKey{"", m.edit.cat})
}

// dropVanishedEdit closes an edit whose row is gone after a rebuild, and
// says that nothing was saved.
func (m *Model) dropVanishedEdit() {
	if m.edit == nil || m.edit.gone || m.editLine() >= 0 {
		return
	}
	m.edit.gone = true
	m.setStatus(m.goneMsg(), true)
}

func (m *Model) goneMsg() string {
	if c := m.edit.create; c != nil {
		switch {
		case c.parentID != "":
			return createLeft
		case c.cat != "":
			return createCategoryLeft
		}
		return createUncategorizedLeft
	}
	if m.edit.id == "" {
		return categoryLeft
	}
	return taskLeft
}

// editKey applies one key press to the edit box. Every key is consumed, q
// included.
func (m *Model) editKey(msg tea.KeyPressMsg) tea.Cmd {
	e := m.edit
	if e.gone {
		switch msg.String() {
		case "esc", "ctrl+c", "enter":
			m.closeEdit()
		default:
			m.setStatus(m.goneMsg(), true)
		}
		return nil
	}
	k := msg.String()
	if e.then != "" {
		if k != "esc" && k != "ctrl+c" {
			return nil // meant for the tree the row is about to give way to
		}
		e.then = ""
	}
	// A paste still looked at may be text to lose.
	if m.armDiscard(k, &e.armed, len(e.steps) > 0 || e.line.String() != string(promptText(e.orig))) {
		return nil
	}
	switch k {
	case "esc", "ctrl+c":
		m.closeEdit()
	case "enter", "ctrl+e":
		e.then = k
		return m.finishEdit(e)
	case "ctrl+v", "alt+v":
		return m.holdFile(e)
	default:
		e.do(&editStep{key: k, text: msg.Text})
	}
	return nil
}

// finishEdit does what enter or ctrl+e pressed on e asked for, once nothing for
// e is being read any more.
func (m *Model) finishEdit(e *inlineEdit) tea.Cmd {
	k := e.then
	if k == "" || e != m.edit || e.gone || m.reading(e) {
		return nil
	}
	e.then = ""
	if k == "enter" {
		return m.saveEdit()
	}
	return m.editInEditor(e)
}

// editInEditor goes on with the box in the editor. The box closes only once the
// editor is on its way; when it cannot start, the box stays with what was typed.
func (m *Model) editInEditor(e *inlineEdit) tea.Cmd {
	var cmd tea.Cmd
	if c := e.create; c != nil {
		cmd = m.createInEditor(c.parentID, c.cat, e.line.String(), e.held)
	} else if t := m.src.Board().Tasks[e.id]; t != nil {
		id := e.id
		cmd = m.editExternally(editor.TaskText(e.line.String(), t.Description), func(text string) {
			m.saveTaskText(id, text)
		}, nil)
	}
	if cmd != nil {
		m.closeEdit()
	}
	return cmd
}

// saveEdit writes the edit box: nothing when the text is unchanged, a
// refusal for an empty title (the box stays open), else the edit or the
// rename. A create row makes its task; a blank title makes nothing, and is
// refused when files are held, so as not to lose them. The box closes once
// the write has landed; a write that failed keeps it open with its text and
// shows the error, so enter can try again.
func (m *Model) saveEdit() tea.Cmd {
	e := m.edit
	text := e.line.String()
	if c := e.create; c != nil {
		title := strings.TrimSpace(text)
		if title == "" && len(e.held) > 0 {
			m.setStatus(emptyTitle, true)
			return nil
		}
		if title == "" {
			m.closeEdit()
			m.setStatus(createEmpty, false)
			return nil
		}
		r := m.writeCreate(c.parentID, c.cat, title, "", e.held)
		if r.err == nil || r.created != nil {
			m.closeEdit()
		}
		// With nothing made the row stays, drawn at its place on the board
		// as it now is, under the error, for enter to try again.
		m.showCreate(r)
		return nil
	}
	if e.id != "" && strings.TrimSpace(text) == "" {
		m.setStatus(emptyTitle, true)
		return nil
	}
	if text == string(promptText(e.orig)) {
		m.closeEdit()
		return nil
	}
	var err error
	if e.id != "" {
		err = m.writeEdit(e.id, &text, nil)
	} else {
		err = m.writeRename(e.cat, text)
	}
	if err == nil || errors.Is(err, task.ErrReadBack) {
		// The write landed, even when the board could not be read back.
		m.closeEdit()
	}
	m.rebuild()
	if err != nil {
		m.setError(err)
	}
	return nil
}

// inlineRow is the edited line as drawn: the row up to the title, then the
// edit box over the rest of the w cells, all in reverse video like the cursor
// row, with the box's own cursor cell the other way round. On a narrow row
// the part before the title is cut so that the box keeps at least half of it.
func (m *Model) inlineRow(idx int, gutter string, w int) string {
	rw := max(w-ansi.StringWidth(gutter), 0)
	at := m.plain[idx].TitleAt
	head := ansi.Truncate(m.plain[idx].Text, min(at, rw-(rw+1)/2), "")
	box := m.edit.line.view(rw - ansi.StringWidth(head))
	box = strings.NewReplacer(reverseOn, reverseOff, reverseOff, reverseOn).Replace(box)
	row := ansi.Truncate(gutter+head, w, "") + box
	return reverseOn + pad(row, w) + reverseOff
}
