package tui

import "github.com/greendwin/tasker/internal/task"

// The gutter is the two columns the TUI adds in front of every tree line:
// a star on a marked row, blanks otherwise. It is the only thing the TUI adds
// to the CLI's rows.
const (
	gutterMarked = "* "
	gutterPlain  = "  "
)

// toggleMark marks or unmarks the cursor's task. A header has nothing to mark.
func (m *Model) toggleMark() {
	if id := m.cursorLine().TaskID; id != "" {
		if m.marked[id] {
			delete(m.marked, id)
		} else {
			m.marked[id] = true
		}
	}
}

// pruneMarks drops the marks whose task has no line in the tree, so that an
// action never touches a task the person cannot see: one folded away, hidden
// by a, or closed elsewhere.
func (m *Model) pruneMarks() {
	visible := make(map[string]bool, len(m.lines))
	for _, l := range m.lines {
		if l.TaskID != "" {
			visible[l.TaskID] = true
		}
	}
	for id := range m.marked {
		if !visible[id] {
			delete(m.marked, id)
		}
	}
}

// refuseStubs shows the source's refusal of the first stub among ts and
// reports whether there was one. A key that writes calls it before it
// prompts or confirms, so a batch holding a stub is refused whole and the
// user is never asked for an answer that cannot be written.
func (m *Model) refuseStubs(ts ...*task.Task) bool {
	for _, t := range ts {
		if t != nil && t.Unreadable != nil {
			m.setError(&task.UnreadableError{Task: t})
			return true
		}
	}
	return false
}

// targets is what a batch key acts on: the marked tasks in tree order, else
// the cursor's task, else nil (on a header or an empty tree).
func (m *Model) targets() []*task.Task {
	b := m.src.Board()
	var out []*task.Task
	for _, l := range m.lines {
		if l.TaskID != "" && m.marked[l.TaskID] {
			if t := b.Tasks[l.TaskID]; t != nil {
				out = append(out, t)
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	if id := m.cursorLine().TaskID; id != "" {
		if t := b.Tasks[id]; t != nil {
			return []*task.Task{t}
		}
	}
	return nil
}

// visible is targets cut to those that still have a line in the tree, read
// afresh from the current board. Targets are taken when a key is pressed; a
// prompt or confirm answered later calls this first, because a reload in
// between may have taken a task out of the view, and a task the user can no
// longer see is not written.
func (m *Model) visible(targets []*task.Task) []*task.Task {
	b := m.src.Board()
	var out []*task.Task
	for _, t := range targets {
		if m.lineOf(t.ID) >= 0 {
			if cur := b.Tasks[t.ID]; cur != nil {
				out = append(out, cur)
			}
		}
	}
	return out
}

// setStatus shows a transient message on the status bar, in warn style when
// warn is set and dimmed otherwise. The next key press clears it.
func (m *Model) setStatus(text string, warn bool) {
	m.msg, m.msgWarn = text, warn
}
