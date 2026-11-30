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
// subtasks which are not targets themselves asks once for the whole batch,
// and a yes writes with force, as tasker done --force does.
func (m *Model) applyStatus(s task.Status) {
	targets := m.targets()
	if len(targets) == 0 {
		return
	}
	if s.Closed() {
		if n := m.openSubtasks(targets); n > 0 {
			m.confirm(fmt.Sprintf("close %d open subtasks too? y/n", n), func() tea.Cmd {
				m.writeStatus(targets, s, true)
				return nil
			})
			return
		}
	}
	m.writeStatus(targets, s, false)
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

// writeStatus writes each target in turn and stops at the first error. The
// tree is rebuilt either way, so it shows what landed. Marks clear only when
// the whole batch succeeded, so that a failed one can be retried.
func (m *Model) writeStatus(targets []*task.Task, s task.Status, force bool) {
	var err error
	for _, t := range targets {
		if _, err = m.src.SetStatus(t.ID, s, force); err != nil {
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
