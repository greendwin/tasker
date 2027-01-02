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
		m.setMark(id, !m.marked[id])
	}
}

func (m *Model) setMark(id string, mark bool) {
	if mark {
		m.marked[id] = true
	} else {
		delete(m.marked, id)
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
	if t := stubAmong(ts...); t != nil {
		m.setError(&task.UnreadableError{Task: t})
		return true
	}
	return false
}

// stubAmong is the first stub among ts, or nil. It is refuseStubs' check
// without the message, for the hints: a key it refuses is not offered.
func stubAmong(ts ...*task.Task) *task.Task {
	for _, t := range ts {
		if t != nil && t.Unreadable != nil {
			return t
		}
	}
	return nil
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

// msgRank says how much the status bar's message matters: a message never
// replaces one of a higher rank, until the next key press clears the bar.
type msgRank int

const (
	rankNone msgRank = iota
	rankNotice
	rankWarning
	rankError
)

// setStatus shows a transient message on the status bar, in warn style when
// warn is set and dimmed otherwise. The next key press clears it. A warning
// replaces a notice but not an error. A notice (warn false) shown under a
// warning or an error is dropped silently: the bar keeps the higher rank.
func (m *Model) setStatus(text string, warn bool) {
	if warn {
		m.show(text, rankWarning)
		return
	}
	m.show(text, rankNotice)
}

// setNotice shows text dimmed. After a warning from the same key press it is
// appended to it ("<warning> · <notice>"), never shown in its place.
func (m *Model) setNotice(text string) {
	if m.msgRank >= rankWarning && m.msg != "" {
		m.appendMsg(text)
		return
	}
	m.show(text, rankNotice)
}

// msgSep stands between a message and what is appended to it.
const msgSep = " · "

// appendMsg adds " · <text>" to the message already on the bar, keeping its
// rank and style.
func (m *Model) appendMsg(text string) {
	m.msg += msgSep + text
}

// show replaces the message unless the bar holds a higher rank.
func (m *Model) show(text string, rank msgRank) {
	if rank < m.msgRank {
		return
	}
	m.msg, m.msgRank, m.msgWarn = text, rank, rank >= rankWarning
}

// clearMsg empties the bar's message and its rank.
func (m *Model) clearMsg() {
	m.msg, m.msgRank, m.msgWarn = "", rankNone, false
}
