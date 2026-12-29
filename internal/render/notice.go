package render

import (
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/task"
)

// Headline is the line a mutating command opens with: "Task ab1 created".
// The verb is the command's own — "created", "added", "started", and so on.
// The task is named exactly as a row names it, so the ref printed here is the
// ref the reader can type back. b is the board the ref is typed against; t may
// have left it already.
func Headline(b *task.Board, t *task.Task, verb string, o Options) string {
	st := NewStyles(o.Color)
	start := 0
	if t.Alias == "" {
		start = uniqueStarts(b, o)[t.ID]
	}
	return st.Success("Task ") + styleRef(t, Ref(t), start, st) + st.Success(" "+verb) + "\n"
}

// HeaderRefPainter returns what prints a task of b as HeaderRef names it, in
// the colours of a row's ref.
func HeaderRefPainter(b *task.Board, o Options) func(*task.Task) string {
	st := NewStyles(o.Color)
	starts := uniqueStarts(b, o)
	return func(t *task.Task) string { return styleRef(t, HeaderRef(t), starts[t.ID], st) }
}

// uniqueStarts is Board.UniqueStarts, or nil without colour, which is all it
// is used for.
func uniqueStarts(b *task.Board, o Options) map[string]int {
	if !o.Color {
		return nil
	}
	return b.UniqueStarts()
}

// Refusal is how OpenSubtasks words what is in the way of a command. Do is what
// the reader is to do with that work first, "Finish", and Open is what the
// work is called: "unfinished", which includes work in review, or "open".
type Refusal struct{ Do, Open string }

// OpenSubtasks is the refusal a closing verb prints when the task it names
// still has work beneath it that blocks the command and --force was not given.
// open is every descendant in the way, drawn flat at one level of indent.
//
// No row is marked: nothing was changed, and "<<<" says a command changed this.
// The markers are shown as --all shows them, because a list headed
// "Unfinished subtasks" or "Open subtasks" whose marker column is blank
// throughout reads as a defect.
func OpenSubtasks(b *task.Board, t *task.Task, open []*task.Task, words Refusal, o Options) string {
	st := NewStyles(o.Color)

	var out strings.Builder
	out.WriteString(st.Warn("Task "+Ref(t)+" has "+words.Open+" subtasks") + "\n")
	out.WriteString(words.Do + " its " + words.Open + " subtasks first, or use --force\n")
	out.WriteString("\n")
	out.WriteString(st.Section(strings.ToUpper(words.Open[:1])+words.Open[1:]+" subtasks:") + "\n")
	starts := uniqueStarts(b, o)
	for _, sub := range open {
		out.WriteString(Row(sub, 1, starts[sub.ID], true, nil, st) + "\n")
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
