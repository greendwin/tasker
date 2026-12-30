package tui

import (
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/editor"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// labelChange is one task's labels to add and remove.
type labelChange struct {
	id          string
	add, remove []string
}

// writeLabels sets every change in one command with the summary verb, then
// finishes as every batch write does (finishWrite). When the board cannot be
// read back, the status bar lists the tasks whose labels changed and landed.
func (m *Model) writeLabels(verb string, changes []labelChange) {
	ids := make([]string, len(changes))
	for i, c := range changes {
		ids[i] = c.id
	}
	var landed []*task.Task
	err := m.command(func() (render.Summary, error) {
		named := m.tasksByID(ids)
		summary := render.Summary{Verb: verb, Named: named}
		for _, c := range changes {
			changed, err := m.src.SetLabels(c.id, c.add, c.remove)
			if changed && (err == nil || errors.Is(err, task.ErrReadBack)) {
				landed = append(landed, m.tasksByID([]string{c.id})...)
			}
			if err != nil {
				return summary, err
			}
		}
		return summary, nil
	})
	if !m.finishWrite(err) {
		m.reportLanded(err, landed)
	}
}

// toggleTodo marks the targets todo, or clears their todo labels. When any
// target lacks a todo label, the key marks those that lack one with "todo";
// when every target has one, it removes each target's own todo labels.
func (m *Model) toggleTodo() {
	targets := m.targets()
	if len(targets) == 0 || m.refuseStubs(targets...) {
		return
	}
	var changes []labelChange
	for _, t := range targets {
		if len(task.TodoLabels(t)) == 0 {
			changes = append(changes, labelChange{id: t.ID, add: []string{task.TodoLabel}})
		}
	}
	verb := "todo"
	if len(changes) == 0 {
		verb = "untodo"
		for _, t := range targets {
			changes = append(changes, labelChange{id: t.ID, remove: task.TodoLabels(t)})
		}
	}
	m.writeLabels(verb, changes)
}

// editLabels asks for the targets' labels, prefilled with those they all
// share, and writes the difference: labels typed that a target lacks are
// added to it, and prefilled labels that were deleted are removed from it.
// A label only some targets carry is never removed. Every label is checked
// before any task is written.
func (m *Model) editLabels() {
	targets := m.targets()
	if len(targets) == 0 || m.refuseStubs(targets...) {
		return
	}
	shared := slices.Clone(targets[0].Labels)
	for _, t := range targets[1:] {
		shared = slices.DeleteFunc(shared, func(l string) bool { return !slices.Contains(t.Labels, l) })
	}
	// A label the prompt cannot spell back (whitespace, say) is left out, so the
	// edit never touches it.
	shared = slices.DeleteFunc(shared, func(l string) bool { return task.ValidateLabel(l) != nil })
	slices.Sort(shared)
	m.ask(prompt{label: "labels: ", line: newLineEdit(strings.Join(shared, " ")), complete: m.wordOffer, submit: func(text string) tea.Cmd {
		want := strings.Fields(text)
		var remove []string
		for _, l := range shared {
			if !slices.Contains(want, l) {
				remove = append(remove, l)
			}
		}
		// A label every target already carries is kept, not added, so it is not
		// checked: a todo/all from before it was reserved must stay editable.
		var added []string
		for _, l := range want {
			if !slices.Contains(shared, l) {
				added = append(added, l)
			}
		}
		if err := m.src.CheckLabels(added, remove); err != nil {
			m.setError(err)
			return nil
		}
		var changes []labelChange
		still := m.visible(targets)
		if len(still) == 0 {
			m.setStatus("nothing written: the tasks left the view", true)
			return nil
		}
		for _, t := range still {
			var add []string
			for _, l := range want {
				if !slices.Contains(t.Labels, l) && !slices.Contains(add, l) {
					add = append(add, l)
				}
			}
			if len(add) > 0 || len(remove) > 0 {
				changes = append(changes, labelChange{id: t.ID, add: add, remove: remove})
			}
		}
		if len(changes) == 0 {
			m.setStatus("nothing written: no label changed", false)
			return nil
		}
		m.writeLabels("label", changes)
		return nil
	}})
}

// addComment opens the editor on an empty file and adds what is saved as a
// comment on the cursor's task. An empty text writes nothing.
func (m *Model) addComment() tea.Cmd {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if t == nil || m.refuseStubs(t) {
		return nil
	}
	return m.editExternally("", func(text string) {
		if editor.Clean(text) == "" {
			m.setStatus("nothing written: the comment was empty", false)
			return
		}
		err := m.command(func() (render.Summary, error) {
			return render.Summary{Verb: "comment", Named: m.tasksByID([]string{t.ID})}, m.src.AddComment(t.ID, text)
		})
		if err == nil || errors.Is(err, task.ErrReadBack) {
			m.commented = true
		}
		m.rebuild()
		if err != nil {
			m.setError(err)
		}
	}, nil)
}
