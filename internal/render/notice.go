package render

import (
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/task"
)

// Headline is the line a mutating command opens with: "Task ab1 created".
// The verb is the command's own — "created", "added", "started", and so on.
// The task is named exactly as a row names it, so the ref printed here is the
// ref the reader can type back.
func Headline(t *task.Task, verb string, o Options) string {
	st := NewStyles(o.Color)
	return st.Success("Task ") + st.Ref(Ref(t)) + st.Success(" "+verb) + "\n"
}

// OpenSubtasks is the refusal a closing verb prints when the task it names
// still has unfinished work beneath it and --force was not given. verb is what
// the reader is to do with that work first — "Finish" for done, "Cancel" for
// cancel, "Review" for review — and open is every descendant in the way,
// drawn flat at one level of indent.
//
// The wording keys on verb: "Review" speaks of open subtasks, since only open
// work blocks a review; every other verb speaks of unfinished ones, which
// include those in review.
//
// No row is marked: nothing was changed, and "<<<" says a command changed this.
// The markers are shown as --all shows them, because a list headed
// "Unfinished subtasks" or "Open subtasks" whose marker column is blank
// throughout reads as a defect.
func OpenSubtasks(b *task.Board, t *task.Task, open []*task.Task, verb string, o Options) string {
	st := NewStyles(o.Color)

	var out strings.Builder
	word, heading := "unfinished", "Unfinished subtasks:"
	if verb == "Review" {
		word, heading = "open", "Open subtasks:"
	}
	out.WriteString(st.Warn("Task "+Ref(t)+" has "+word+" subtasks") + "\n")
	out.WriteString(verb + " its " + word + " subtasks first, or use --force\n")
	out.WriteString("\n")
	out.WriteString(st.Section(heading) + "\n")
	for _, sub := range open {
		out.WriteString(Row(sub, 1, isSubtask(b, sub), true, nil, st) + "\n")
	}
	return out.String()
}

// Reclaimed is the notice that a new task took its alias from a closed one,
// which is what happens once all 260 two-character aliases are held. It names
// the task that lost the alias the way the board will name it from now on: by
// its id prefix, since it no longer has an alias of its own.
func Reclaimed(alias string, from *task.Task, o Options) string {
	st := NewStyles(o.Color)
	line := fmt.Sprintf("%s reclaimed from %s (%s)", alias, Ref(from), StripControl(from.Title))
	return st.Count(line) + "\n"
}
