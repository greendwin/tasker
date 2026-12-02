package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/task"
)

// setCategory asks for a category and gives it to every target. The prompt
// is prefilled with the cursor story's category, which is empty when the
// cursor is not on a root story; an empty answer ungroups. Only root stories
// have a category, so a batch with any other task is refused before the
// first write. Targets that left the view while the prompt was open are
// skipped (see visible).
func (m *Model) setCategory() {
	targets := m.targets()
	if len(targets) == 0 {
		return
	}
	var prefill string
	if t := m.src.Board().Tasks[m.cursorLine().TaskID]; t != nil && t.ParentID == "" {
		if c := m.src.Board().CategoryByID[t.CatID]; c != nil {
			prefill = c.Name
		}
	}
	m.ask(prompt{label: "category: ", input: []rune(prefill), submit: func(cat string) tea.Cmd {
		cat = strings.TrimSpace(cat)
		live := m.visible(targets)
		if len(live) == 0 {
			return nil
		}
		for _, t := range live {
			if t.ParentID != "" {
				m.setStatus("only root stories have a category", true)
				return nil
			}
		}
		m.writeBatch(live, func(t *task.Task) error {
			_, err := m.src.MoveToCategory(t.ID, cat)
			return err
		})
		return nil
	}})
}

// reparent asks for a parent ref and moves every target under it; an empty
// answer makes the targets roots. The text is passed on as typed, apart from
// surrounding whitespace, so the source resolves it as the CLI does. Every
// target is checked before the first is moved, so a refusal writes nothing.
// Targets that left the view while the prompt was open are skipped.
func (m *Model) reparent() {
	targets := m.targets()
	if len(targets) == 0 {
		return
	}
	m.ask(prompt{label: "move under (empty for root): ", submit: func(parent string) tea.Cmd {
		parent = strings.TrimSpace(parent)
		live := m.visible(targets)
		if len(live) == 0 {
			return nil
		}
		for _, t := range live {
			if err := m.src.CheckMove(t.ID, parent); err != nil {
				m.setError(err)
				return nil
			}
		}
		m.writeBatch(live, func(t *task.Task) error {
			_, err := m.src.Move(t.ID, parent)
			return err
		})
		return nil
	}})
}

// writeBatch applies write to each target in turn and stops at the first
// error. The tree is rebuilt either way, so it shows what landed. Marks
// clear only when the whole batch succeeded, so that a failed one can be
// retried.
func (m *Model) writeBatch(targets []*task.Task, write func(*task.Task) error) {
	var err error
	for _, t := range targets {
		if err = write(t); err != nil {
			break
		}
	}
	m.rebuild()
	if err != nil {
		m.setError(err)
		return
	}
	clear(m.marked)
}
