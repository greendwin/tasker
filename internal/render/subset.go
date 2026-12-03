package render

import "github.com/greendwin/tasker/internal/task"

// Subset renders the tasks in vis as List does — grouped by category, with no
// header for a category none of them is in. all opens the pending markers,
// as ListAll does. keep is the listing's filter, which the subtask counts
// are taken under.
func Subset(b *task.Board, vis map[string]bool, keep Filter, all bool, o Options) string {
	return tree(b, vis, keep, all, false, false, o)
}

// ReviewSet is every task awaiting review together with the ancestors that
// place it in the tree.
func ReviewSet(b *task.Board) map[string]bool {
	vis := map[string]bool{}
	for _, t := range b.Tasks {
		if t.Status == task.StatusInReview {
			withAncestors(b, vis, t)
		}
	}
	return vis
}

// SubtreeSet is each root, its ancestors, and its descendants: the open ones
// only unless all, though an open task under a closed one still brings the
// closed one in, as List does. A named root is always included, closed or
// not.
func SubtreeSet(b *task.Board, roots []*task.Task, all bool) map[string]bool {
	vis := map[string]bool{}
	for _, r := range roots {
		withAncestors(b, vis, r)
		for _, d := range b.Descendants(r.ID) {
			if all || !d.Status.Closed() {
				withAncestors(b, vis, d)
			}
		}
	}
	return vis
}

func withAncestors(b *task.Board, vis map[string]bool, t *task.Task) {
	vis[t.ID] = true
	for _, a := range b.Ancestors(t.ID) {
		vis[a.ID] = true
	}
}
