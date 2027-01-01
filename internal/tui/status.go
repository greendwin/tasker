package tui

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// mode is what the keyboard currently means: normal keys, a question in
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
	// modeOpen shows the window that asks which image to open.
	modeOpen
)

// setError shows a write error in the status bar, in warn style. The error
// is cut to one line and loses its "tasker: " prefix, as the CLI's does.
func (m *Model) setError(err error) {
	m.show(render.StripControl(oneLine(strings.TrimPrefix(err.Error(), "tasker: "))), rankError)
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
// task already in s is reset to pending. With marks it is always s.
func (m *Model) toggled(s task.Status) task.Status {
	if len(m.marked) > 0 {
		return s
	}
	if t := m.src.Board().Tasks[m.cursorLine().TaskID]; t != nil && t.Status == s {
		return task.StatusPending
	}
	return s
}

// applyStatus sets every target's status in one call, so the source judges
// the whole batch at once. A close or a review that would also move subtasks
// which are not targets asks once for the whole batch, for k, the key pressed,
// to answer, and then writes with force. Until then the tree previews
// their new status in dimmed boxes.
func (m *Model) applyStatus(s task.Status, k string) {
	targets := m.targets()
	if len(targets) == 0 || m.refuseStubs(targets...) {
		return
	}
	if len(m.marked) == 0 && targets[0].Status == s {
		return
	}
	if len(m.subtasksBehind(targets, s)) > 0 {
		m.askStatus(targets, s, k)
		return
	}
	_ = m.writeStatus(targets, s, func(ids []string) ([]*task.Task, error) {
		return m.src.SetStatuses(ids, s, false)
	})
}

// askStatus asks whether to move the subtasks of targets to s with them. The
// answer is for the subtasks the question was last drawn with; with others by
// then nothing is written and it is asked again.
func (m *Model) askStatus(targets []*task.Task, s task.Status, k string) {
	words := askWords[s]
	var shown []string
	m.confirm(&question{
		badge: words.badge, style: words.style(m.styles()), key: k,
		look: func() (string, map[string]task.Status, bool) {
			live := m.visible(targets)
			behind := m.subtasksBehind(live, s)
			shown = slices.Sorted(maps.Keys(behind))
			as := make(map[string]task.Status, len(live)+len(behind))
			for id := range behind {
				as[id] = s
			}
			for _, t := range live {
				as[t.ID] = s
			}
			if len(behind) == 0 {
				return "no " + words.open + " subtasks left", as, len(live) > 0
			}
			hidden := ""
			if n := m.outOfSight(behind); n > 0 {
				hidden = fmt.Sprintf(", %d hidden", n)
			}
			return fmt.Sprintf("%d %s %s too%s?", len(behind), words.open, subtaskNoun(len(behind)), hidden), as, true
		},
		yes: func() {
			live := m.visible(targets)
			if len(live) == 0 {
				return
			}
			err := m.writeStatus(live, s, func(ids []string) ([]*task.Task, error) {
				return m.src.SetStatusesOver(ids, s, shown)
			})
			if errors.Is(err, task.ErrMoreSubtasks) {
				m.askStatus(live, s, k)
			}
		},
	})
}

// askWords are the badge of the question a status asks, its style, and what
// it calls the subtasks it would move too.
var askWords = map[task.Status]struct {
	badge, open string
	style       func(render.Styles) func(string) string
}{
	task.StatusInReview:  {"REVIEW", "open", func(st render.Styles) func(string) string { return st.Review }},
	task.StatusDone:      {"DONE", "unfinished", func(st render.Styles) func(string) string { return st.Done }},
	task.StatusCancelled: {"CANCEL", "unfinished", func(st render.Styles) func(string) string { return st.Mark }},
}

func subtaskNoun(n int) string {
	if n == 1 {
		return "subtask"
	}
	return "subtasks"
}

// subtasksBehind is the ids of the descendants of targets that are behind s in
// rank, leaving out those that are targets: the batch moves them itself. A
// status that is not a review or a close has nothing behind it.
func (m *Model) subtasksBehind(targets []*task.Task, s task.Status) map[string]bool {
	b := m.src.Board()
	behind := map[string]bool{}
	for _, t := range targets {
		for _, d := range b.Descendants(t.ID) {
			if d.Status.Rank() < s.Rank() {
				behind[d.ID] = true
			}
		}
	}
	for _, t := range targets {
		delete(behind, t.ID)
	}
	return behind
}

// outOfSight is how many of the tasks ids have no row, as a filter hides them.
func (m *Model) outOfSight(ids map[string]bool) int {
	n := len(ids)
	for _, l := range m.lines {
		if ids[l.TaskID] {
			n--
		}
	}
	return n
}

// writeStatus sets the status of all targets to s in one source call, set, then
// finishes as every batch write does (finishWrite). It returns set's error; an
// ErrMoreSubtasks is not shown, as the caller asks again.
func (m *Model) writeStatus(targets []*task.Task, s task.Status, set func(ids []string) ([]*task.Task, error)) error {
	ids := idsOf(targets)
	words := statusWords[s]
	var written []*task.Task
	err := m.command(func() (render.Summary, error) {
		named := m.tasksByID(ids)
		var err error
		written, err = set(ids)
		summary := render.Summary{Verb: words.verb, Named: named}
		summary.Also = render.AlsoGroups(words.changed, notNamed(written, ids))
		return summary, err
	})
	if errors.Is(err, task.ErrMoreSubtasks) {
		m.rebuild()
		return err
	}
	if !m.finishWrite(err) {
		m.reportLanded(err, written)
	}
	return err
}
