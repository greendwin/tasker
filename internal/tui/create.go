package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/editor"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// create asks for a title and makes a task: a sibling of the cursor's task
// (c) or its child (C). A sibling of a root story is a story in the same
// category; on a header it is a story in that header's category, and on an
// empty tree an uncategorised one. A child needs a task to hang from.
//
// Nothing is made on or under a stub, nor filed under one: such a create is
// refused before the prompt, with the message the source would give, and on
// the needs-a-newer-tasker header with the one every category action gives.
func (m *Model) create(child bool) {
	l := m.cursorLine()
	b := m.src.Board()
	t := b.Tasks[l.TaskID]
	if m.refuseStubs(t) {
		return
	}
	var parentID, cat string
	switch {
	case child && t == nil:
		return
	case child:
		parentID = t.ID
	case t != nil && t.ParentID != "":
		parentID = t.ParentID
	case t != nil:
		cat = t.CatToWrite()
	case l.Cat == task.UnreadableGroup:
		m.setStatus(groupNotACategory, true)
		return
	default:
		cat = l.Cat // a header's category; "" on an empty tree
	}
	if m.refuseStubs(b.Tasks[parentID], b.Tasks[cat]) {
		return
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
		// the cursor may move while the editor runs. The file is
		// editor.TaskText: "# title", then the description.
		return m.editExternally(editor.TaskText(title, ""), func(text string) {
			title, _, description := editor.ParseTaskText(text)
			if title == "" {
				m.setStatus("nothing created: the title was empty", false)
				return
			}
			m.finishCreate(parentID, cat, title, description)
		})
	}})
}

// finishCreate writes the task, then puts the cursor on it. The board has
// reloaded by then; a folded category is unfolded first so that the new task
// has a line to stand on. A reclaimed alias is a notice, not an error.
func (m *Model) finishCreate(parentRef, cat, title, description string) {
	var created, reclaimed *task.Task
	var pulled []*task.Task
	err := m.command(func() (render.Summary, error) {
		var target string
		if p := m.src.Board().Tasks[parentRef]; p != nil {
			target = "under " + render.HeaderRef(p)
		}
		var err error
		created, reclaimed, pulled, err = m.src.Create(title, parentRef, description, cat)
		if created == nil {
			return render.Summary{}, err
		}
		summary := render.Summary{Verb: "new", Named: []*task.Task{created}, Words: []string{strconv.Quote(created.Title)}, Target: target}
		if len(pulled) > 0 {
			summary.Also = []render.SummaryGroup{{Label: "pulled back", Tasks: pulled}}
		}
		return summary, err
	})
	if err != nil {
		m.rebuild()
		m.setError(err)
		if len(pulled) > 0 {
			refs := make([]string, len(pulled))
			for i, p := range pulled {
				refs[i] = render.HeaderRef(p)
			}
			m.msg += " · pulled back: " + strings.Join(refs, ", ")
		}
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
		m.setNotice("alias " + created.Alias + " reclaimed from closed " + render.Ref(reclaimed))
	}
}

// rootCat is the group key of the root story that id belongs to: a stub
// root, like a story filed under one, is drawn in the unreadable group.
func (m *Model) rootCat(id string) string {
	b := m.src.Board()
	t := b.Tasks[id]
	for t != nil && t.ParentID != "" {
		t = b.Tasks[t.ParentID]
	}
	if t == nil {
		return ""
	}
	if t.Unreadable != nil {
		return task.UnreadableGroup
	}
	return t.CatID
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

// writeEdit is one edit command: a title, a description, or both.
func (m *Model) writeEdit(id string, title, description *string) error {
	return m.command(func() (render.Summary, error) {
		summary := render.Summary{Verb: "edit", Named: m.tasksByID([]string{id})}
		_, err := m.src.Edit(id, title, description)
		return summary, err
	})
}

// editTitle asks for the cursor task's title, prefilled, and writes it.
func (m *Model) editTitle() {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if t == nil || m.refuseStubs(t) {
		return
	}
	m.ask(prompt{label: "title: ", input: []rune(t.Title), submit: func(title string) tea.Cmd {
		if m.lineOf(t.ID) < 0 {
			return nil // it left the view while the prompt was open
		}
		err := m.writeEdit(t.ID, &title, nil)
		m.rebuild()
		if err != nil {
			m.setError(err)
		}
		return nil
	}})
}
