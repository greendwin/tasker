package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// newCategory asks for a name and creates the category, then puts the cursor
// on its header.
func (m *Model) newCategory() {
	m.ask(prompt{label: "new category: ", submit: func(name string) tea.Cmd {
		var c *task.Category
		err := m.command(func() (render.Summary, error) {
			var err error
			c, err = m.src.NewCategory(name)
			if err != nil {
				return render.Summary{}, err
			}
			return render.Summary{Verb: "cat new", Words: []string{c.Name}}, nil
		})
		m.rebuild()
		if err != nil {
			m.setError(err)
			return nil
		}
		if c != nil {
			if i := m.find(lineKey{cat: c.ID}); i >= 0 {
				m.moveTo(i)
			}
		}
		return nil
	}})
}

// notACategory is why a category action does nothing on the
// (uncategorized) group: it is where stories without one are shown.
const notACategory = "(uncategorized) is not a category"

// groupNotACategory is the same for the needs-a-newer-tasker group.
const groupNotACategory = task.UnreadableGroup + " is not a category"

// notACategoryMsg is why a category action does nothing on the virtual group
// with category cat, or "" when cat is a real category.
func notACategoryMsg(cat string) string {
	switch cat {
	case "":
		return notACategory
	case task.UnreadableGroup:
		return groupNotACategory
	}
	return ""
}

// renameCategory asks for the name of the category the cursor's header
// stands for, prefilled with the current one. The uncategorized group has no
// category to rename.
func (m *Model) renameCategory(l render.Line) {
	if msg := notACategoryMsg(l.Cat); msg != "" {
		m.setStatus(msg, true)
		return
	}
	c := m.src.Board().CategoryByID[l.Cat]
	if c == nil {
		return
	}
	id := c.ID
	m.ask(prompt{label: "rename category: ", line: newLineEdit(c.Name), submit: func(name string) tea.Cmd {
		err := m.command(func() (render.Summary, error) {
			old := m.categoryName(id)
			if _, err := m.src.RenameCategory(id, name); err != nil {
				return render.Summary{}, err
			}
			return render.Summary{Verb: "cat rename", Words: []string{old, m.categoryName(id)}}, nil
		})
		m.rebuild()
		if err != nil {
			m.setError(err)
		}
		return nil
	}})
}

// reorderCategory moves the cursor's category one shown category down or up,
// as a swap. The uncategorized group is always last: it never moves and is
// never passed to the source. At an edge nothing is written.
func (m *Model) reorderCategory(down bool) {
	var heads []string
	at := -1
	for i, l := range m.lines {
		if m.isHeader(l) && notACategoryMsg(l.Cat) == "" {
			if i == m.cursor {
				at = len(heads)
			}
			heads = append(heads, l.Cat)
		}
	}
	if at < 0 {
		if l := m.cursorLine(); m.isHeader(l) {
			m.setStatus(notACategoryMsg(l.Cat), true)
		}
		return
	}
	// anchor is the category the moved one goes after, "" for the front.
	var anchor string
	switch {
	case down && at+1 < len(heads):
		anchor = heads[at+1]
	case !down && at >= 2:
		anchor = heads[at-2]
	case !down && at == 1:
	default:
		return
	}
	moved := []string{heads[at]}
	err := m.command(func() (render.Summary, error) {
		summary := render.Summary{Verb: "order", Words: []string{m.categoryName(moved[0])}, Target: "first"}
		if anchor == "" {
			_, err := m.src.OrderCategoriesFront(moved)
			return summary, err
		}
		summary.Target = "after " + m.categoryName(anchor)
		_, err := m.src.OrderCategories(anchor, moved)
		return summary, err
	})
	m.rebuild()
	if err != nil {
		m.setError(err)
	}
}
