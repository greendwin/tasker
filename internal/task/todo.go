package task

import "strings"

// TodoLabel is the label that marks a task as something to do. A scoped mark
// is "todo/<scope>", so one board can hold several to-do lists.
const TodoLabel = "todo"

// TodoAll is the scope word that means every scope: --todo with no value is
// --todo=all. It is reserved, so no task is marked todo/all.
const TodoAll = "all"

// TodoScope is the label for a scope: "todo" for none, else "todo/<scope>".
func TodoScope(scope string) string {
	if scope == "" {
		return TodoLabel
	}
	return TodoLabel + "/" + scope
}

// IsTodo reports whether label is "todo" or a scoped "todo/...".
func IsTodo(label string) bool {
	return label == TodoLabel || strings.HasPrefix(label, TodoLabel+"/")
}

// TodoLabels is the task's todo labels, in the order it carries them.
func TodoLabels(t *Task) []string {
	var out []string
	for _, l := range t.Labels {
		if IsTodo(l) {
			out = append(out, l)
		}
	}
	return out
}
