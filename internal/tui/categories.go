package tui

import (
	"strings"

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
			return render.Summary{Verb: "cat new", Words: []string{strings.TrimSpace(name)}}, err
		})
		m.rebuild()
		if err != nil {
			m.setError(err)
			return nil
		}
		if c != nil {
			if i := m.find(lineKey{cat: c.ID}); i >= 0 {
				m.moveTo(i)
			} else if m.filter.on() {
				m.setStatus(c.Name+" is created; the filter hides it", false)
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

// writeRename renames category id to name, as one command.
func (m *Model) writeRename(id, name string) error {
	return m.command(func() (render.Summary, error) {
		summary := render.Summary{Verb: "cat rename", Words: []string{m.categoryName(id), strings.TrimSpace(name)}}
		_, err := m.src.RenameCategory(id, name)
		return summary, err
	})
}
