package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/render"
)

// newCategory asks for a name and creates the category, then puts the cursor
// on its header.
func (m *Model) newCategory() {
	m.ask(prompt{label: "new category: ", submit: func(name string) tea.Cmd {
		c, err := m.src.NewCategory(name)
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

// renameCategory asks for the name of the category the cursor's header
// stands for, prefilled with the current one. The uncategorized group has no
// category to rename.
func (m *Model) renameCategory(l render.Line) {
	if l.Cat == "" {
		m.setStatus(notACategory, true)
		return
	}
	c := m.src.Board().CategoryByID[l.Cat]
	if c == nil {
		return
	}
	id := c.ID
	m.ask(prompt{label: "rename category: ", input: []rune(c.Name), submit: func(name string) tea.Cmd {
		_, err := m.src.RenameCategory(id, name)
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
		if m.isHeader(l) && l.Cat != "" {
			if i == m.cursor {
				at = len(heads)
			}
			heads = append(heads, l.Cat)
		}
	}
	if at < 0 {
		if l := m.cursorLine(); m.isHeader(l) && l.Cat == "" {
			m.setStatus(notACategory, true)
		}
		return
	}
	var err error
	switch {
	case down && at+1 < len(heads):
		_, err = m.src.OrderCategories(heads[at+1], []string{heads[at]})
	case !down && at >= 2:
		_, err = m.src.OrderCategories(heads[at-2], []string{heads[at]})
	case !down && at == 1:
		_, err = m.src.OrderCategoriesFront([]string{heads[at]})
	default:
		return
	}
	m.rebuild()
	if err != nil {
		m.setError(err)
	}
}
