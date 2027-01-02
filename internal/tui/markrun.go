package tui

// markRun is the steps of one way that shift+↓ or shift+↑ took in a row, the
// last one last. Any other key ends it.
type markRun struct {
	dir   int     // 1 down, -1 up
	at    lineKey // the line the last step left the cursor on
	steps []markStep
}

// markStep is the line a step left and the task it marked there, "" for none.
type markStep struct {
	from   lineKey
	marked string
}

// marksRows reports whether k is a key of a run (see markAndGo).
func marksRows(k string) bool {
	switch k {
	case "shift+down", "J", "shift+up", "K":
		return true
	}
	return false
}

// markAndGo marks the cursor's task and moves the cursor a line in dir. On the
// last line that way it stays. Against the run under way it takes back the last
// step instead. A header has nothing to mark, and a row that is there only for a
// match beneath it is passed: space marks it.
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
			delete(m.marked, last.marked)
			m.moveTo(i)
			return
		}
		*r = markRun{dir: dir} // the row it came from is gone
	}
	step := markStep{from: keyOf(line)}
	if id := line.TaskID; id != "" && !line.Dim && !m.marked[id] {
		m.marked[id], step.marked = true, id
	}
	m.moveTo(m.cursor + dir)
	r.at = keyOf(m.cursorLine())
	if step.marked != "" || r.at != step.from {
		r.steps = append(r.steps, step)
	}
}
