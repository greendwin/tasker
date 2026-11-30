package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/render"
)

// create asks for a title and makes a task: a sibling of the cursor's task
// (c) or its child (C). A sibling of a root story is a story in the same
// category; on a header it is a story in that header's category, and on an
// empty tree an uncategorised one. A child needs a task to hang from.
func (m *Model) create(child bool) {
	l := m.cursorLine()
	b := m.src.Board()
	t := b.Tasks[l.TaskID]
	var parentID, cat string
	switch {
	case child && t == nil:
		return
	case child:
		parentID = t.ID
	case t != nil && t.ParentID != "":
		parentID = t.ParentID
	case t != nil:
		cat = t.Cat
	default:
		cat = l.Cat // a header's category; "" on an empty tree
	}
	label := "new story: "
	if parentID != "" {
		label = "new task under " + render.Ref(b.Tasks[parentID]) + ": "
	}
	m.ask(prompt{label: label, submit: func(title string) tea.Cmd {
		if title = strings.TrimSpace(title); title != "" {
			m.finishCreate(parentID, cat, title, "")
		}
		return nil
	}, editor: func(title string) tea.Cmd {
		// parentID and cat were captured when c or C was pressed, because
		// the cursor may move while the editor runs. The file reads like a
		// commit message: the title, then the description.
		return m.editExternally(title+"\n\n", func(text string) {
			title, description, _ := strings.Cut(text, "\n")
			if title = strings.TrimSpace(title); title == "" {
				m.setStatus("nothing created: the title was empty", false)
				return
			}
			m.finishCreate(parentID, cat, title, dropBlankLines(description))
		})
	}})
}

// dropBlankLines removes the blank lines that open s, keeping the indent of
// the first line with text: leading whitespace can be content, as in a code
// block. The end of s was already trimmed by editor.Clean.
func dropBlankLines(s string) string {
	for {
		line, rest, ok := strings.Cut(s, "\n")
		if !ok || strings.TrimSpace(line) != "" {
			if strings.TrimSpace(s) == "" {
				return ""
			}
			return s
		}
		s = rest
	}
}

// finishCreate writes the task, then puts the cursor on it. The board has
// reloaded by then; a folded category is unfolded first so that the new task
// has a line to stand on. A reclaimed alias is a notice, not an error.
func (m *Model) finishCreate(parentRef, cat, title, description string) {
	created, reclaimed, err := m.src.Create(title, parentRef, description, cat)
	if err != nil {
		m.rebuild()
		m.setError(err)
		return
	}
	if created != nil {
		delete(m.folded, m.rootCat(created.ID))
	}
	m.rebuild()
	if created != nil {
		if i := m.lineOf(created.ID); i >= 0 {
			m.moveTo(i)
		}
	}
	if created != nil && reclaimed != nil {
		m.setStatus("alias "+created.Alias+" reclaimed from closed "+render.Ref(reclaimed), false)
	}
}

// rootCat is the category of the root story that id belongs to.
func (m *Model) rootCat(id string) string {
	b := m.src.Board()
	t := b.Tasks[id]
	for t != nil && t.ParentID != "" {
		t = b.Tasks[t.ParentID]
	}
	if t == nil {
		return ""
	}
	return t.Cat
}

// lineOf is the index of the line for task id, or -1.
func (m *Model) lineOf(id string) int {
	for i, l := range m.lines {
		if l.TaskID == id {
			return i
		}
	}
	return -1
}

// editTitle asks for the cursor task's title, prefilled, and writes it.
func (m *Model) editTitle() {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if t == nil {
		return
	}
	m.ask(prompt{label: "title: ", input: []rune(t.Title), submit: func(title string) tea.Cmd {
		if m.lineOf(t.ID) < 0 {
			return nil // it left the view while the prompt was open
		}
		_, err := m.src.Edit(t.ID, &title, nil)
		m.rebuild()
		if err != nil {
			m.setError(err)
		}
		return nil
	}})
}
