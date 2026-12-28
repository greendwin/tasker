package render

import (
	"slices"

	"github.com/greendwin/tasker/internal/task"
)

// Subset renders the tasks in vis as List does — grouped by category, with no
// header for a category none of them is in. all opens the pending markers,
// as ListAll does. keep is the listing's filter, which the subtask counts
// are taken under.
func Subset(b *task.Board, vis map[string]bool, keep Filter, all bool, o Options) string {
	return listing{b: b, vis: vis, keep: keep, showPending: all}.tree(false, o)
}

// MatchSet is every task match accepts together with the ancestors that
// place it in the tree.
func MatchSet(b *task.Board, match func(*task.Task) bool) map[string]bool {
	vis := map[string]bool{}
	for _, t := range b.Tasks {
		if match(t) {
			withAncestors(b, vis, t)
		}
	}
	return vis
}

// ReviewSet is the MatchSet of the tasks awaiting review.
func ReviewSet(b *task.Board) map[string]bool {
	return MatchSet(b, func(t *task.Task) bool { return t.Status == task.StatusInReview })
}

// TodoSet is the MatchSet of the tasks marked todo: the open ones only,
// unless all. See HasTodo for scope.
func TodoSet(b *task.Board, scope string, all bool) map[string]bool {
	todo := HasTodo(scope)
	return MatchSet(b, func(t *task.Task) bool { return (all || !t.Status.Closed()) && todo(t) })
}

// HasTodo is a test for the todo mark. Scope "" accepts "todo" and "todo/*";
// otherwise only the exact "todo/<scope>".
func HasTodo(scope string) func(*task.Task) bool {
	match := task.IsTodo
	if scope != "" {
		label := task.TodoScope(scope)
		match = func(l string) bool { return l == label }
	}
	return func(t *task.Task) bool { return slices.ContainsFunc(t.Labels, match) }
}

// SubtreeSet is each root, its ancestors, and its descendants: the open ones
// only unless all, though an open task under a closed one still brings the
// closed one in, as List does. A named root is always included, closed or
// not. A stub's descendants include the stories filed under it.
func SubtreeSet(b *task.Board, roots []*task.Task, all bool) map[string]bool {
	vis := map[string]bool{}
	for _, r := range roots {
		withAncestors(b, vis, r)
		for _, d := range beneath(b, r) {
			if all || !d.Status.Closed() {
				withAncestors(b, vis, d)
			}
		}
	}
	return vis
}

// beneath is every task drawn below t: its descendants, and for a stub also
// the stories filed under it with theirs.
func beneath(b *task.Board, t *task.Task) []*task.Task {
	out := b.Descendants(t.ID)
	if t.Unreadable != nil {
		for _, s := range b.FiledUnder[t.ID] {
			out = append(append(out, s), b.Descendants(s.ID)...)
		}
	}
	return out
}

// withAncestors adds t and every task it is drawn beneath: its ancestors and,
// for a story filed under a stub, that stub (showStub).
func withAncestors(b *task.Board, vis map[string]bool, t *task.Task) {
	vis[t.ID] = true
	showStub(b, t, vis)
	for _, a := range b.Ancestors(t.ID) {
		vis[a.ID] = true
		showStub(b, a, vis)
	}
}
