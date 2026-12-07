package render

import (
	"fmt"

	"github.com/greendwin/tasker/internal/task"
)

// taskCount is "N tasks", or "1 task".
func taskCount(n int) string {
	if n == 1 {
		return "1 task"
	}
	return fmt.Sprintf("%d tasks", n)
}

// stubLabel is "?? <id7>", how a stub is named on screen. A stub's text is
// ids and fixed words only, so it needs no control-character filtering.
func stubLabel(t *task.Task) string { return "?? " + shortID(t) }

// stubRow is a stub's list row: a closed row's style, "?? <id7>" in place of
// the ref and title, and "cannot be read" when the entity is damaged.
func stubRow(t *task.Task, level int, annots []string, st Styles) string {
	text := stubLabel(t)
	if !t.Unreadable.Newer {
		text += " cannot be read"
	}
	indent := ""
	for i := 0; i < level; i++ {
		indent += "  "
	}
	return annotate(indent+text, indent+st.Done(text), annots)
}

// stubHeadline is the first line of a stub's view.
func stubHeadline(t *task.Task) string {
	if t.Unreadable.Newer {
		return stubLabel(t) + ": needs a newer tasker"
	}
	if r := stripControl(t.Unreadable.Reason); r != "" {
		return stubLabel(t) + ": cannot be read: " + r
	}
	return stubLabel(t) + ": cannot be read"
}

// UnreadableWarnings is the CLI's warning lines, without the
// "tasker: warning: " prefix: one line counting the entities that need a newer
// tasker, then one line per damaged entity.
func UnreadableWarnings(b *task.Board) []string {
	var out []string
	newer := 0
	var damaged []*task.Task
	for _, s := range b.Stubs() {
		if s.Unreadable.Newer {
			newer++
		} else {
			damaged = append(damaged, s)
		}
	}
	switch {
	case newer == 1:
		out = append(out, "1 task needs a newer tasker")
	case newer > 1:
		out = append(out, fmt.Sprintf("%d tasks need a newer tasker", newer))
	}
	for _, s := range damaged {
		line := "task " + shortID(s) + " cannot be read"
		if r := stripControl(s.Unreadable.Reason); r != "" {
			line += ": " + r
		}
		out = append(out, line)
	}
	return out
}

// UnreadableStatus is the TUI's one-line summary, "" when nothing is
// unreadable.
func UnreadableStatus(b *task.Board) string {
	newer, damaged := 0, 0
	for _, s := range b.Stubs() {
		if s.Unreadable.Newer {
			newer++
		} else {
			damaged++
		}
	}
	var out string
	switch {
	case newer == 1:
		out = "1 task needs a newer tasker"
	case newer > 1:
		out = fmt.Sprintf("%d tasks need a newer tasker", newer)
	}
	if damaged > 0 {
		if out != "" {
			out += "; "
		}
		out += fmt.Sprintf("%d cannot be read", damaged)
	}
	return out
}
