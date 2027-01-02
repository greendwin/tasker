package render

import (
	"fmt"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/task"
)

// commentTimeLayout is how a comment's timestamp is printed, in local time.
const commentTimeLayout = "2006-01-02 15:04"

// commentBodyIndent is the indentation of a comment's body, one level deeper
// than the "  <author> · <time>" line it belongs to.
const commentBodyIndent = "    "

// fileIndent is the indentation of a file's line beneath "Files:".
const fileIndent = "  "

// View renders one task in full: its row, then the description, labels,
// files, subtasks and comments it has. A section with nothing in it is left
// out entirely, so a bare task renders as a single line and nothing else.
//
// Unlike List this is not a tree: there is no category header, no leading
// blank line, and no grandchild — a child with descendants of its own says so
// through its "(+N subtasks)" annotation instead.
func View(b *task.Board, t *task.Task, o Options) string {
	var out strings.Builder
	out.WriteString(Detail(b, t, o))
	writeRepairs(&out, b.Repairs, NewStyles(o.Color))
	return out.String()
}

// Detail is View without the board-wide repairs aside: the task alone, for a
// reader such as the TUI that reports the repairs somewhere else.
func Detail(b *task.Board, t *task.Task, o Options) string {
	st := NewStyles(o.Color)
	starts := uniqueStarts(b, o)

	var out strings.Builder
	// Pending markers are shown here, unlike in a list row: on a single
	// task there is no column of rows to keep quiet, and "[ ]" is the
	// task's state.
	if t.Unreadable != nil {
		out.WriteString(stubHeadline(t))
	} else {
		head, _ := row(t, HeaderRef(t), false, 0, starts[t.ID], true, nil, st)
		out.WriteString(head)
	}
	out.WriteString("\n")

	// Everything below comes from the store as the title does, so it is
	// filtered as the title is: stored text must never be able to emit an
	// escape sequence of its own.
	if desc := strings.TrimRight(StripControlMultiline(t.Description), " \t\n"); desc != "" {
		fmt.Fprintf(&out, "\n%s\n", desc)
	}
	if len(t.Labels) > 0 {
		labels := make([]string, len(t.Labels))
		for i, l := range t.Labels {
			l = StripControl(l)
			labels[i] = st.Label(l)(l)
		}
		fmt.Fprintf(&out, "\n%s %s\n", st.Section("Labels:"), strings.Join(labels, ", "))
	}
	if len(t.Files) > 0 {
		fmt.Fprintf(&out, "\n%s\n", st.Section("Files:"))
		lines := FileLines(t, o.FileState, st)
		if o.Width > 0 {
			lines = FileLinesIn(t, o.FileState, st, o.Width-len(fileIndent))
		}
		for _, line := range lines {
			fmt.Fprintf(&out, "%s%s\n", fileIndent, line)
		}
	}
	children := b.Children[t.ID]
	if t.Unreadable != nil {
		children = append(append([]*task.Task(nil), children...), b.FiledUnder[t.ID]...)
	}
	if len(children) > 0 {
		fmt.Fprintf(&out, "\n%s\n", st.Section("Subtasks:"))
		for _, c := range children {
			// Closed children are listed too — this is the one place that
			// shows a task's whole contents — but their pending siblings
			// keep the quiet marker a list row gives them.
			out.WriteString(Row(c, 1, starts[c.ID], false, childAnnotations(b, c, st), st))
			out.WriteString("\n")
		}
	}
	if len(t.Comments) > 0 {
		fmt.Fprintf(&out, "\n%s\n", st.Section("Comments:"))
		for i, c := range t.Comments {
			if i > 0 {
				// A blank line between comments, so that a multi-line body
				// cannot run into the next author's line.
				out.WriteString("\n")
			}
			writeComment(&out, c, st)
		}
	}
	return out.String()
}

// repairIndent is the indentation of one repair line beneath the heading that
// counts them, the same one a view indents a subtask row by.
const repairIndent = "  "

// writeRepairs is the aside a view ends with when the board it reads from did
// not match what is stored: a dangling parent link, a parent cycle, a
// duplicate alias, or a missing order key, each of which the board resolves
// in memory so the tree can be drawn at all. Saying so is what keeps the
// difference from being silent — a subtask that became a story is otherwise
// indistinguishable from one that always was one. Nothing is written to the
// repository, which is why the lines report what was done "for display".
//
// It is a view's aside alone: a tree command draws many tasks and would
// repeat it on every run, and the reader of one task is the reader who can
// act on it.
func writeRepairs(out *strings.Builder, repairs []task.Repair, st Styles) {
	if len(repairs) == 0 {
		return
	}

	heading := fmt.Sprintf("%d inconsistencies repaired for display:", len(repairs))
	if len(repairs) == 1 {
		heading = "1 inconsistency repaired for display:"
	}
	fmt.Fprintf(out, "\n%s\n", st.Count(heading))
	for _, repair := range repairs {
		fmt.Fprintf(out, "%s%s\n", repairIndent, st.Count(StripControl(repair.Message)))
	}
}

// writeComment emits one comment: its author and local time, then its body
// indented beneath them, the time dimmed. An empty body leaves just the author line.
func writeComment(out *strings.Builder, c task.Comment, st Styles) {
	fmt.Fprintf(out, "  %s %s\n", StripControl(c.Author), st.Count("· "+localTime(c.At)))
	for _, line := range bodyLines(c.Body) {
		fmt.Fprintf(out, "%s%s\n", commentBodyIndent, line)
	}
}

// localTime is a comment timestamp as the reader's machine shows it: git-bug
// records an absolute time, and a time zone is the one thing a stored
// timestamp cannot carry for its reader.
func localTime(at time.Time) string { return at.Local().Format(commentTimeLayout) }

// bodyLines is a comment body as it reaches the screen: filtered of control
// characters, then split into the lines to indent, dropping the trailing
// blank one a body ending in a newline would otherwise add. A body that is
// only whitespace yields no lines at all. A CRLF body loses its carriage
// returns to the filter, so it splits on the newline like any other.
func bodyLines(body string) []string {
	body = strings.TrimRight(StripControlMultiline(body), " \t\n")
	if body == "" {
		return nil
	}
	return strings.Split(body, "\n")
}

// childAnnotations is a subtask row's annotation column in a view: the count
// of its own subtasks, if it has any. View draws closed subtasks and no
// grandchildren, so every subtask of a child counts and none is drawn.
func childAnnotations(b *task.Board, t *task.Task, st Styles) []string {
	if a := subtaskCount(expandCount(b, t, nil, Every), st); a != "" {
		return []string{a}
	}
	return nil
}
