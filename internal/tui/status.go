package tui

import (
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// mode is what the keyboard currently means: normal keys, a y/n question in
// the status row, or a line prompt in it.
type mode int

const (
	modeNormal mode = iota
	modeConfirm
	modePrompt
	// modeEdit edits a title in place on its row; modeMove places the
	// movers with a placeholder row. Both keep the normal status bar, with
	// a badge naming the mode.
	modeEdit
	modeMove
	// modeKeys shows the key window; esc, ? and q close it and ctrl+c quits.
	modeKeys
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
	m.show(oneLine(strings.TrimPrefix(err.Error(), "tasker: ")), rankError)
}

// appendRefs adds " · <label>: <refs>" to the error setError just showed;
// with no tasks it adds nothing.
func (m *Model) appendRefs(label string, ts []*task.Task) {
	if len(ts) == 0 {
		return
	}
	m.appendMsg(label + ": " + headerRefs(ts))
}

// headerRefs is the refs of ts as the status bar lists them.
func headerRefs(ts []*task.Task) string {
	refs := make([]string, len(ts))
	for i, t := range ts {
		refs[i] = render.HeaderRef(t)
	}
	return strings.Join(refs, ", ")
}

// reportLanded lists landed after the error setError just showed, when err
// says the board could not be read back: the tree is redrawn off the board
// as it was, so the status bar is the one place that says what landed. The
// next refresh redraws the tree.
func (m *Model) reportLanded(err error, landed []*task.Task) {
	if errors.Is(err, task.ErrReadBack) {
		m.appendRefs("landed", dedupe(landed))
	}
}

// toggled is the status a status key for s sets: s, except that the cursor
// task already in s goes back to its previous status. Marks never go back.
func (m *Model) toggled(s task.Status) task.Status {
	if len(m.marked) > 0 {
		return s
	}
	if t := m.src.Board().Tasks[m.cursorLine().TaskID]; t != nil && t.Status == s {
		return t.PrevStatus
	}
	return s
}

// applyStatus sets every target's status in one call, so the source judges
// the whole batch at once. A close or a review that would also move subtasks
// which are not targets asks once for the whole batch, and writes with force
// when the user says yes.
func (m *Model) applyStatus(s task.Status) {
	targets := m.targets()
	if len(targets) == 0 || m.refuseStubs(targets...) {
		return
	}
	if len(m.marked) == 0 && targets[0].Status == s {
		return
	}
	if n := m.subtasksBehind(targets, s); n > 0 {
		question := closeQuestion(n)
		if s == task.StatusInReview {
			question = fmt.Sprintf("move %d open %s to review too? y/n", n, subtaskNoun(n))
		}
		m.confirm(question, func() tea.Cmd {
			if live := m.visible(targets); len(live) > 0 {
				m.writeStatus(live, s, true)
			}
			return nil
		})
		return
	}
	m.writeStatus(targets, s, false)
}

// closeQuestion asks whether to close n unfinished subtasks with their parent.
func closeQuestion(n int) string {
	return fmt.Sprintf("close %d unfinished %s too? y/n", n, subtaskNoun(n))
}

func subtaskNoun(n int) string {
	if n == 1 {
		return "subtask"
	}
	return "subtasks"
}

// subtasksBehind counts the descendants of targets that are behind s in rank,
// each once, leaving out those that are targets: the batch moves them itself.
// A status that is not a review or a close has nothing behind it.
func (m *Model) subtasksBehind(targets []*task.Task, s task.Status) int {
	b := m.src.Board()
	isTarget := make(map[string]bool, len(targets))
	for _, t := range targets {
		isTarget[t.ID] = true
	}
	seen := map[string]bool{}
	for _, t := range targets {
		for _, d := range b.Descendants(t.ID) {
			if d.Status.Rank() < s.Rank() && !isTarget[d.ID] {
				seen[d.ID] = true
			}
		}
	}
	return len(seen)
}

// writeStatus sets the status of all targets in one source call, then
// finishes as every batch write does (finishWrite).
func (m *Model) writeStatus(targets []*task.Task, s task.Status, force bool) {
	ids := idsOf(targets)
	words := statusWords[s]
	var written []*task.Task
	err := m.command(func() (render.Summary, error) {
		named := m.tasksByID(ids)
		var err error
		written, err = m.src.SetStatuses(ids, s, force)
		summary := render.Summary{Verb: words.verb, Named: named}
		summary.Also = render.AlsoGroups(s, words.changed, notNamed(written, ids))
		return summary, err
	})
	if !m.finishWrite(err) {
		m.reportLanded(err, written)
	}
}
