package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/editor"
	"github.com/greendwin/tasker/internal/render"
)

// inlineEdit is a title, or a category name, being edited on its own row.
// Exactly one of id (a task) and cat (a category header) is set.
type inlineEdit struct {
	id, cat string
	line    lineEdit
	orig    string
	// gone is set when the row left the view: the mode stays, swallowing
	// keys, until enter or esc, so typing meant for the box never acts on
	// the row that took its place.
	gone bool
	// armed is set by the first esc over changed text; the next esc
	// discards it.
	armed bool
}

const (
	emptyTitle   = "a task title cannot be empty"
	taskLeft     = "nothing saved: the task left the view"
	categoryLeft = "nothing saved: the category left the view"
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

// closeEdit returns to normal keys.
func (m *Model) closeEdit() {
	m.mode, m.edit = modeNormal, nil
}

// editLine is the index of the line being edited, or -1 when it has left
// the view.
func (m *Model) editLine() int {
	if m.edit == nil {
		return -1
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
	if k == "esc" || k == "ctrl+c" {
		if !e.armed && e.line.String() != string(promptText(e.orig)) {
			e.armed = true
			m.setStatus(discardHint, false)
			return nil
		}
	} else {
		e.armed = false
	}
	switch k {
	case "esc", "ctrl+c":
		m.closeEdit()
	case "enter":
		return m.saveEdit()
	case "ctrl+e":
		if e.id == "" {
			return nil
		}
		t := m.src.Board().Tasks[e.id]
		if t == nil {
			return nil
		}
		id := e.id
		cmd := m.editExternally(editor.TaskText(e.line.String(), t.Description), func(text string) {
			m.saveTaskText(id, text)
		})
		if cmd != nil {
			m.closeEdit()
		}
		return cmd
	default:
		if !e.line.key(k) {
			e.line.insert(msg.Text)
		}
	}
	return nil
}

// saveEdit writes the edit box: nothing when the text is unchanged, a
// refusal for an empty title (the box stays open), else the edit or the
// rename.
func (m *Model) saveEdit() tea.Cmd {
	e := m.edit
	text := e.line.String()
	if e.id != "" && strings.TrimSpace(text) == "" {
		m.setStatus(emptyTitle, true)
		return nil
	}
	m.closeEdit()
	if text == string(promptText(e.orig)) {
		return nil
	}
	var err error
	if e.id != "" {
		err = m.writeEdit(e.id, &text, nil)
	} else {
		err = m.writeRename(e.cat, text)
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
