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
)

// CheckMove reports what Move would refuse, without writing anything: a
// reference that names no task, or a destination under the task's own
// subtree.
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
		p, _, err := a.resolveDestination(parentRef)
		if err != nil {
			return err
		}
		parent = p
	}

	return a.checkMove(t, parent)
}

// resolveDestination resolves ref as a task, and only when it names no task
// as a category: a task ref always wins. Exactly one of the results is set on
// success. A ref that is neither reports the task lookup's own error; one that
// is an ambiguous category reports that.
func (a *App) resolveDestination(ref string) (*task.Task, *task.Category, error) {
	t, err := a.board.Resolve(ref)
	if err == nil {
		return t, nil, nil
	}
	if !errors.Is(err, task.ErrNotFound) {
		return nil, nil, err
	}
	c, cerr := a.board.ResolveCategory(ref)
	if cerr != nil {
		var notFound *task.CategoryNotFoundError
		if errors.As(cerr, &notFound) {
			return nil, nil, err
		}
		return nil, nil, cerr
	}
	return nil, c, nil
}

// MoveToCategory makes the task a root story in the category catRef names, or
// an uncategorized root when catRef is empty, and reports whether anything was
// written. It is one SetLabels call: the parent link comes off, the category
// label is swapped, and the task is re-keyed after the last root. A root
// already in that category is not a change.
func (a *App) MoveToCategory(ref, catRef string) (bool, error) {
	if _, err := a.Heal(); err != nil {
		return false, err
	}
	t, err := a.board.Resolve(ref)
	if err != nil {
		return false, err
	}
	var catID string
	if catRef != "" {
		c, err := a.board.ResolveCategory(catRef)
		if err != nil {
			return false, err
		}
		catID = c.ID
	}
	return a.moveToCategory(t, catID)
}

func (a *App) moveToCategory(t *task.Task, catID string) (bool, error) {
	if err := a.checkMove(t, nil); err != nil {
		return false, err
	}
	if t.ParentID == "" && t.Cat == catID {
		return false, nil
	}

	var add, remove []string
	if t.Cat != "" {
		remove = append(remove, task.CatPrefix+t.Cat)
	}
	if catID != "" {
		add = append(add, task.CatPrefix+catID)
	}
	if t.ParentID != "" {
		remove = append(remove, task.ParentPrefix+t.ParentID)
	}
	// The story goes to the end of the category it joins, also when it was
	// a root already: its old key placed it among different neighbours.
	if t.Ord != "" {
		remove = append(remove, task.OrdPrefix+t.Ord)
	}
	add = append(add, task.OrdPrefix+ordAfter(a.board, nil))

	if err := a.repo.SetLabels(t.ID, add, remove); err != nil {
		return false, err
	}
	if err := a.Reload(); err != nil {
		return false, err
	}
	return true, a.settleAfterMove(t.ID, t.ParentID, !t.Status.Closed())
}

// Move reparents a task — and the subtree hanging off it — under a new
// parent, or out to the root when parentRef is empty, and reports whether
// anything was written. A parentRef that names no task but a category is
// MoveToCategory.
//
// A task already under the asked-for parent is not a change: nothing is
// written and false is returned, the same promise SetStatus and Edit keep.
// Otherwise one SetLabels call carries everything the move touches: the old
// t:parent: and t:ord: come off, the new t:parent: (or none, for a move to
// root) and a fresh ordAfter key go on. Only a root story may carry a
// category: a task moved beneath another task loses its t:cat:, and a task
// moved out to the root gains the t:cat: of the root story it came from.
// Combining all of that into one write is what keeps a reparent one operation
// against the task's history, not two. The parents the move touched then
// follow their children (settleAfterMove), as writes of their own.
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
		p, c, err := a.resolveDestination(parentRef)
		if err != nil {
			return false, err
		}
		if c != nil {
			return a.moveToCategory(t, c.ID)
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
		if root := anc[len(anc)-1]; root.CatID != "" {
			add = append(add, task.CatPrefix+root.CatID)
		}
	}
	add = append(add, task.OrdPrefix+ordAfter(a.board, parent))

	if err := a.repo.SetLabels(t.ID, add, remove); err != nil {
		return false, err
	}
	if err := a.Reload(); err != nil {
		return false, err
	}
	return true, a.settleAfterMove(t.ID, t.ParentID, !t.Status.Closed())
}

// moveFrom is one task a move or order reparented: where it came from and
// whether it was open work.
type moveFrom struct {
	id, oldParentID string
	wasOpen         bool
}

// settleAfterMove is settleAfterMoves for a single task.
func (a *App) settleAfterMove(movedID, oldParentID string, wasOpen bool) error {
	return a.settleAfterMoves([]moveFrom{{movedID, oldParentID, wasOpen}})
}

// settleAfterMoves brings the parents a batch of moves touched in line with
// their children, on the board as it stands after the moves. Open work
// arriving under a closed task reopens the chain above it; an old parent whose
// last open work left is finished, and that close carries upward. The new
// chains are planned first, so an old parent is judged with them already
// reopened, and each parent is judged once for the whole batch. A parent left
// with no children keeps its status, and a closed task moving changes no
// parent.
func (a *App) settleAfterMoves(moves []moveFrom) error {
	var planned []change
	for _, m := range moves {
		// A deleted task is no longer on the board: it reopens nothing.
		if moved := a.board.Tasks[m.id]; m.wasOpen && moved != nil && moved.ParentID != "" {
			planned = append(planned, a.cascade(moved, moved.Status, planned)...)
		}
	}
	for _, m := range moves {
		old := a.board.Tasks[m.oldParentID]
		if !m.wasOpen || old == nil {
			continue
		}
		_, status := statusAfter(planned)
		if !status(old).Closed() && len(a.board.Children[old.ID]) > 0 &&
			allChildrenClosed(a.board, old, status) {
			planned = append(planned, change{task: old, to: task.StatusDone})
			planned = append(planned, a.cascade(old, task.StatusDone, planned)...)
		}
	}
	return a.applyChanges(planned)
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

	return nil
}
