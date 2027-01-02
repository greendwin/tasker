package tui

import "github.com/greendwin/tasker/internal/render"

// markRun is the steps of one way that shift+↓ or shift+↑ took in a row, the
// last one last. Any other key ends it.
type markRun struct {
	dir   int     // 1 down, -1 up
	kind  runKind // what it does to every row, set by the first task it meets
	at    lineKey // the line the last step left the cursor on
	steps []markStep
}

type runKind int

const (
	runUndecided runKind = iota
	runMarks
	runUnmarks
)

// markStep is the line a step left and the task whose mark it changed there, ""
// for none.
type markStep struct {
	from    lineKey
	changed string
}

// marksRows reports whether k is a key of a run (see markAndGo).
func marksRows(k string) bool {
	switch k {
	case "shift+down", "J", "shift+up", "K":
		return true
	}
	return false
}

// runKindAt is what a step from line does: as the run under way, or else by
// whether the line's task is marked. A header decides nothing, and neither does
// a row that is there only for a match beneath it, unless it is marked.
func (m *Model) runKindAt(line render.Line) runKind {
	r, id := &m.marking, line.TaskID
	switch {
	case len(r.steps) > 0 && r.at == keyOf(line) && r.kind != runUndecided:
		return r.kind
	case id != "" && m.marked[id]:
		return runUnmarks
	case id != "" && !line.Dim:
		return runMarks
	}
	return runUndecided
}

// markAndGo marks or unmarks the cursor's task, as the run does (see runKindAt),
// and moves the cursor a line in dir. On the last line that way it stays.
// Against the run under way it takes back the last step instead. A run that
// marks passes a dimmed row: space marks it.
func (m *Model) markAndGo(dir int) {
	line := m.cursorLine()
	r := &m.marking
	if len(r.steps) == 0 || r.at != keyOf(line) {
		*r = markRun{dir: dir}
	}
	if dir != r.dir {
		last := r.steps[len(r.steps)-1]
		if i := m.find(last.from); i >= 0 {
			r.steps, r.at = r.steps[:len(r.steps)-1], last.from
			if last.changed != "" {
				m.setMark(last.changed, r.kind == runUnmarks)
			}
			m.moveTo(i)
			return
		}
		*r = markRun{dir: dir} // the row it came from is gone
	}
	step := markStep{from: keyOf(line)}
	r.kind = m.runKindAt(line)
	if id := line.TaskID; id != "" {
		mark := r.kind == runMarks
		if m.marked[id] != mark && !(mark && line.Dim) {
			m.setMark(id, mark)
			step.changed = id
		}
	}
	m.moveTo(m.cursor + dir)
	r.at = keyOf(m.cursorLine())
	if step.changed != "" || r.at != step.from {
		r.steps = append(r.steps, step)
	}
}

// markRunHint says what the next step of a run does to the cursor's task.
func markRunHint(m *Model) string {
	if m.keyCtx()&ctxTask == 0 {
		return ""
	}
	if m.runKindAt(m.cursorLine()) == runUnmarks {
		return "unmark"
	}
	return "mark"
}
