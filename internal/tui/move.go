package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// setCategory asks for a category and gives it to every target. The prompt
// is prefilled with the cursor story's category, which is empty when the
// cursor is not on a root story; an empty answer ungroups. Only root stories
// have a category, so a batch with any other task is refused before the
// first write, and so is one holding a stub, before the prompt. Targets that
// left the view while the prompt was open are skipped (see visible).
func (m *Model) setCategory() {
	targets := m.targets()
	if len(targets) == 0 || m.refuseStubs(targets...) {
		return
	}
	var prefill string
	if t := m.src.Board().Tasks[m.cursorLine().TaskID]; t != nil && t.ParentID == "" {
		if c := m.src.Board().CategoryByID[t.CatID]; c != nil {
			prefill = c.Name
		}
	}
	m.ask(prompt{label: "category: ", line: newLineEdit(prefill), submit: func(cat string) tea.Cmd {
		cat = strings.TrimSpace(cat)
		if cat == task.UnreadableGroup {
			m.setStatus(groupNotACategory, true)
			return nil
		}
		cur := m.cursorLine().TaskID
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
		target := "to no category"
		if cat != "" {
			target = "to " + m.categoryName(cat)
		}
		var landed []*task.Task
		err := m.command(func() (render.Summary, error) {
			summary := render.Summary{Verb: "move", Named: m.tasksByID(idsOf(live)), Target: target}
			return summary, m.writeEach(live, func(t *task.Task) error {
				moved, err := m.src.MoveToCategory(t.ID, cat)
				if moved {
					landed = append(landed, t)
				}
				return err
			})
		})
		if m.finishWrite(err) {
			m.follow(idsOf(live), cur)
		} else {
			m.reportLanded(err, landed)
		}
		return nil
	}})
}

// reparent (M) asks for a parent ref and moves every target under it; an empty
// answer makes the targets roots. The text is passed on as typed, apart from
// surrounding whitespace, so the source resolves it as the CLI does. Every
// target is checked before the first is moved, so a refusal writes nothing.
// Targets that left the view while the prompt was open are skipped.
func (m *Model) reparent() {
	targets := m.targets()
	if len(targets) == 0 || m.refuseStubs(targets...) {
		return
	}
	m.ask(prompt{label: "move under (empty for root): ", submit: func(parent string) tea.Cmd {
		parent = strings.TrimSpace(parent)
		cur := m.cursorLine().TaskID
		live := m.visible(targets)
		if len(live) == 0 {
			return nil
		}
		// landed is every task the moves wrote: each one moved, and the
		// ancestors pulled back for it.
		var landed []*task.Task
		err := m.command(func() (render.Summary, error) {
			for _, t := range live {
				if err := m.src.CheckMove(t.ID, parent); err != nil {
					return render.Summary{}, err
				}
			}
			summary := render.Summary{Verb: "move", Named: m.tasksByID(idsOf(live)), Target: m.moveTarget(parent)}
			var pulledBack []*task.Task
			err := m.writeEach(live, func(t *task.Task) error {
				moved, pulled, err := m.src.Move(t.ID, parent)
				if moved {
					landed = append(landed, t)
				}
				landed = append(landed, pulled...)
				pulledBack = append(pulledBack, pulled...)
				return err
			})
			if pulled := dedupe(pulledBack); len(pulled) > 0 {
				summary.Also = []render.SummaryGroup{{Label: "pulled back", Tasks: pulled}}
			}
			return summary, err
		})
		if m.finishWrite(err) {
			m.follow(idsOf(live), cur)
		} else {
			m.reportLanded(err, landed)
		}
		return nil
	}})
}

// writeEach applies write to each target in turn and stops at the first
// error, which it returns.
func (m *Model) writeEach(targets []*task.Task, write func(*task.Task) error) error {
	for _, t := range targets {
		if err := write(t); err != nil {
			return err
		}
	}
	return nil
}

// finishWrite ends a batch write: the tree is rebuilt either way, so it shows
// what landed. A warning the command reported is already in the status bar
// (see command), and a failure replaces it. Marks clear only when the whole batch succeeded, so that a
// failed one can be retried; a failure shows err instead. It reports whether
// the batch succeeded.
func (m *Model) finishWrite(err error) bool {
	m.rebuild()
	if err != nil {
		m.setError(err)
		return false
	}
	clear(m.marked)
	return true
}

// follow puts the cursor on a task a move just placed: cur, the cursor's own
// task taken before the write, when it was among ids, else the first of them.
// It is taken before the write because the rebuild after it has already moved
// the cursor off a task whose line went away. A line's key carries its
// category, so a task that changed category is not found again by rebuild;
// follow looks it up by id. A folded destination is unfolded first. A task
// with no row (a closed one, hidden) leaves the cursor where it is.
func (m *Model) follow(ids []string, cur string) {
	if len(ids) == 0 {
		return
	}
	id := ids[0]
	if cur != "" && slices.Contains(ids, cur) {
		id = cur
	}
	if cat := m.rootCat(id); m.folded[cat] {
		m.fold(cat, false)
	}
	if i := m.lineOf(id); i >= 0 {
		m.moveTo(i)
	}
}

func idsOf(ts []*task.Task) []string {
	ids := make([]string, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	return ids
}
