package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/task"
)

// mode is what the keyboard currently means: normal keys, a y/n question in
// the status row, or a line prompt in it.
type mode int

const (
	modeNormal mode = iota
	modeConfirm
	modePrompt
)

// confirm asks question in the status row. A y runs yes; any other key
// cancels, so nothing is written by accident.
func (m *Model) confirm(question string, yes func() tea.Cmd) {
	m.mode, m.question, m.pending = modeConfirm, question, yes
}

// confirmKey answers the open question. The key is consumed either way:
// nothing but y has a meaning here, and q is no exception.
func (m *Model) confirmKey(k string) tea.Cmd {
	yes := m.pending
	m.mode, m.question, m.pending = modeNormal, "", nil
	if k == "y" && yes != nil {
		return yes()
	}
	return nil
}

// setError shows a write error in the status bar, in warn style. The error
// is cut to one line and loses its "tasker: " prefix, as the CLI's does.
func (m *Model) setError(err error) {
	m.setStatus(oneLine(strings.TrimPrefix(err.Error(), "tasker: ")), true)
}

// applyStatus sets every target's status. Closing tasks that have open
// subtasks which are not targets themselves asks once for the whole batch.
// A close that passes that gate writes with force, as tasker done --force
// does: either the user said yes, or every open subtask is a target, and the
// parent, written first, would be refused for them without it.
func (m *Model) applyStatus(s task.Status) {
	targets := m.targets()
	if len(targets) == 0 {
		return
	}
	if s == task.StatusInReview {
		// Only a task without subtasks goes to review; the source would
		// refuse a parent too, but only after the targets before it were
		// written, so the whole batch is judged here first.
		b := m.src.Board()
		for _, t := range targets {
			if len(b.Children[t.ID]) > 0 {
				m.setStatus(refOf(t)+" has subtasks; only a task without subtasks goes to review", true)
				return
			}
		}
	}
	if !s.Closed() {
		m.writeStatus(targets, s, false)
		return
	}
	if n := m.openSubtasks(targets); n > 0 {
		m.confirm(fmt.Sprintf("close %d open subtasks too? y/n", n), func() tea.Cmd {
			if live := m.visible(targets); len(live) > 0 {
				m.writeStatus(live, s, true)
			}
			return nil
		})
		return
	}
	m.writeStatus(targets, s, true)
}

// openSubtasks counts the open descendants of targets, each once, leaving
// out those that are targets: they are closed by the batch itself.
func (m *Model) openSubtasks(targets []*task.Task) int {
	b := m.src.Board()
	isTarget := make(map[string]bool, len(targets))
	for _, t := range targets {
		isTarget[t.ID] = true
	}
	seen := map[string]bool{}
	for _, t := range targets {
		for _, d := range b.Descendants(t.ID) {
			if !d.Status.Closed() && !isTarget[d.ID] {
				seen[d.ID] = true
			}
		}
	}
	return len(seen)
}

// writeStatus sets each target's status through writeBatch.
func (m *Model) writeStatus(targets []*task.Task, s task.Status, force bool) {
	m.writeBatch(targets, func(t *task.Task) error {
		_, err := m.src.SetStatus(t.ID, s, force)
		return err
	})
}

// refOf is how a status message names a task: its alias, or its short id.
func refOf(t *task.Task) string {
	if t.Alias != "" {
		return t.Alias
	}
	return t.ID[:7]
}
