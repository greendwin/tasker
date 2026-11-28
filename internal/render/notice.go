package render

import (
	"fmt"

	"github.com/greendwin/tasker/internal/task"
)

// Headline is the line a mutating command opens with: "Task ab1 created".
// The verb is the command's own — "created", "added", "started", and so on.
// The task is named exactly as a row names it, so the ref printed here is the
// ref the reader can type back.
func Headline(t *task.Task, verb string, o Options) string {
	st := NewStyles(o.Color)
	return st.Success("Task ") + st.Ref(ref(t)) + st.Success(" "+verb) + "\n"
}

// Reclaimed is the notice that a new task took its alias from a closed one,
// which is what happens once all 260 two-character aliases are held. It names
// the task that lost the alias the way the board will name it from now on: by
// its id prefix, since it no longer has an alias of its own.
func Reclaimed(alias string, from *task.Task, o Options) string {
	st := NewStyles(o.Color)
	line := fmt.Sprintf("%s reclaimed from %s (%s)", alias, ref(from), stripControl(from.Title))
	return st.Count(line) + "\n"
}
