package app

import (
	"errors"

	"github.com/greendwin/tasker/internal/task"
)

var (
	// ErrMoveUnderSelf reports a move that would make a task its own ancestor:
	// under itself, under a child, or under any other task beneath it. The
	// hierarchy is a tree, and a cycle is the one shape a tree cannot hold.
	ErrMoveUnderSelf = errors.New("tasker: a task cannot be moved under itself or its own subtask")
	// ErrSubtreeTooDeep reports a move that the task itself would survive but
	// its own subtask would not: moving nests what hangs beneath a task along
	// with it, so the whole subtree has to fit within maxDepth, not just the
	// task named.
	ErrSubtreeTooDeep = errors.New("tasker: the moved task has subtasks of its own and would nest more than three levels deep")
)

// CheckMove reports what Move would refuse, without writing anything: a
// reference that names no task, a destination under the task's own subtree,
// or a depth the move or its subtree would not survive.
//
// It exists for the same reason CheckStatus does: a command that moves
// several references at once has to refuse the whole run before the first one
// is written, and checking as it goes would let an earlier reference be moved
// while a later one still refuses.
func (a *App) CheckMove(ref, parentRef string) error {
	t, err := a.board.Resolve(ref)
	if err != nil {
		return err
	}

	var parent *task.Task
	if parentRef != "" {
		p, err := a.board.Resolve(parentRef)
		if err != nil {
			return err
		}
		parent = p
	}

	return a.checkMove(t, parent)
}

// Move reparents a task — and the subtree hanging off it — under a new
// parent, or out to the root when parentRef is empty, and reports whether
// anything was written.
//
// A task already under the asked-for parent is not a change: nothing is
// written and false is returned, the same promise SetStatus and Edit keep.
// Otherwise one SetLabels call carries everything the move touches: the old
// t:parent: and t:ord: come off, the new t:parent: (or none, for a move to
// root) and a fresh ordAfter key go on. Only a root story may carry a
// category: a task moved beneath another task loses its t:cat:, and a task
// moved out to the root gains the t:cat: of the root story it came from.
// Combining all of that into one write is what keeps a reparent one operation
// against the task's history, not two.
func (a *App) Move(ref, parentRef string) (bool, error) {
	if _, err := a.Heal(); err != nil {
		return false, err
	}

	t, err := a.board.Resolve(ref)
	if err != nil {
		return false, err
	}

	var parent *task.Task
	if parentRef != "" {
		p, err := a.board.Resolve(parentRef)
		if err != nil {
			return false, err
		}
		parent = p
	}

	if err := a.checkMove(t, parent); err != nil {
		return false, err
	}

	var newParentID string
	if parent != nil {
		newParentID = parent.ID
	}
	if t.ParentID == newParentID {
		return false, nil
	}

	var add, remove []string
	if t.ParentID != "" {
		remove = append(remove, task.ParentPrefix+t.ParentID)
	}
	remove = append(remove, task.OrdPrefix+t.Ord)
	if newParentID != "" {
		add = append(add, task.ParentPrefix+newParentID)
		if t.Cat != "" {
			// Only a root story carries a category; a task moved beneath
			// another task no longer qualifies for the one it had.
			remove = append(remove, task.CatPrefix+t.Cat)
		}
	} else if anc := a.board.Ancestors(t.ID); len(anc) > 0 {
		// A task moved out to the root takes the category of the story it
		// came from, so it stays in the group it was listed under.
		if root := anc[len(anc)-1]; root.Cat != "" {
			add = append(add, task.CatPrefix+root.Cat)
		}
	}
	add = append(add, task.OrdPrefix+ordAfter(a.board, parent))

	if err := a.repo.SetLabels(t.ID, add, remove); err != nil {
		return false, err
	}
	if err := a.Reload(); err != nil {
		return false, err
	}
	return true, nil
}

// checkMove is the validation CheckMove and Move share, once ref and
// parentRef have each been resolved to a *task.Task (parent is nil for a move
// to root).
func (a *App) checkMove(t, parent *task.Task) error {
	if parent != nil {
		if parent.ID == t.ID {
			return ErrMoveUnderSelf
		}
		for _, d := range a.board.Descendants(t.ID) {
			if d.ID == parent.ID {
				return ErrMoveUnderSelf
			}
		}
	}

	depth := 0
	if parent != nil {
		depth = a.board.Depth(parent.ID)
	}
	height := subtreeHeight(a.board, t)
	if depth+height > maxDepth {
		if depth+1 > maxDepth {
			return ErrTooDeep
		}
		return ErrSubtreeTooDeep
	}
	return nil
}

// subtreeHeight is how many levels t's own subtree spans: 1 for a leaf, and
// one more for every level its deepest descendant sits below it. It is what
// the depth rule checks against the new parent's depth, because moving a task
// carries everything beneath it along with it — the subtree has to fit, not
// just the task named.
func subtreeHeight(b *task.Board, t *task.Task) int {
	base := b.Depth(t.ID)
	height := 1
	for _, d := range b.Descendants(t.ID) {
		if rel := b.Depth(d.ID) - base + 1; rel > height {
			height = rel
		}
	}
	return height
}
