package app

import (
	"errors"
	"fmt"

	"github.com/greendwin/tasker/internal/task"
)

// ErrNothingToOrder reports an order with nothing to place: a lone reference
// is not an instruction, because there is nothing to group it after and
// --front was not given either.
var ErrNothingToOrder = errors.New("tasker: name a task to place after the anchor, or use --front")

// ErrAnchorIsMoving is the errors.Is target for the refusal to place a task
// after itself: the concrete error is an *AnchorIsMovingError, which names
// the anchor. task.PlaceAfter reports the same situation as ErrNotSibling,
// which describes its own precondition ("anchor must not be a member of
// moving") rather than what the user did; Order translates it here, before
// PlaceAfter is ever called, into a refusal that names what was typed and
// what to do instead.
var ErrAnchorIsMoving = errors.New("tasker: an anchor cannot be one of the tasks grouped after it")

// AnchorIsMovingError reports that anchorRef and one of movedRefs named the
// same task: there is nothing beside the anchor for it to be grouped after.
type AnchorIsMovingError struct {
	// Anchor is the task both the anchor reference and the repeated moved
	// reference resolved to.
	Anchor *task.Task
}

func (e *AnchorIsMovingError) Error() string {
	return fmt.Sprintf(
		"tasker: %s is the anchor; name a different sibling to group it after, or use --front",
		e.Anchor.ID)
}

// Is lets errors.Is(err, ErrAnchorIsMoving) recognise an *AnchorIsMovingError.
func (e *AnchorIsMovingError) Is(target error) bool {
	return target == ErrAnchorIsMoving
}

// Order groups movedRefs, in the order given, directly after the task named
// by anchorRef among its siblings.
//
// A moved task that is not already a sibling of the anchor is reparented
// under the anchor's own parent first — under the same cycle rule CheckMove
// applies, dropping the category of a story that is no longer a root, and
// taking the anchor's category when it is pulled out to the root — folded into the one SetLabels call that also carries its
// new order key, so a task pulled in from another parent costs tasker one
// operation, not two.
//
// It returns every task it wrote, read off the board as it stands
// afterward, in the order it wrote them. An order that already holds —
// nothing to reparent, and every key already where PlaceAfter would put it —
// writes nothing and returns nil, nil, the same promise SetStatus keeps.
func (a *App) Order(anchorRef string, movedRefs []string) ([]*task.Task, error) {
	if len(movedRefs) == 0 {
		return nil, ErrNothingToOrder
	}

	if _, err := a.Heal(); err != nil {
		return nil, err
	}

	anchor, err := a.board.Resolve(anchorRef)
	if err != nil {
		return nil, err
	}
	moving, err := a.resolveAll(movedRefs)
	if err != nil {
		return nil, err
	}
	if memberOf(moving, anchor.ID) {
		return nil, &AnchorIsMovingError{Anchor: anchor}
	}

	var anchorParent *task.Task
	if anchor.ParentID != "" {
		anchorParent = a.board.Tasks[anchor.ParentID]
	}

	reparenting, err := a.checkReparenting(moving, anchor.ParentID, anchorParent)
	if err != nil {
		return nil, err
	}

	siblings := siblingsWith(a.board, anchor.ParentID, moving)
	placements, err := task.PlaceAfter(siblings, anchor, moving)
	if err != nil {
		return nil, err
	}

	return a.writeOrder(moving, reparenting, anchor.ParentID, anchor.CatID, placements)
}

// OrderFront groups refs, in the order given, so that they lead every other
// sibling of the first one named: the first reference's parent is the
// sibling set the whole run is judged against, symmetrically with how Order
// takes its sibling set from an anchor it was given explicitly. A later
// reference that is not already one of that parent's children is reparented
// under it first, with exactly the validation Order gives a pulled-in task,
// folded into its own one operation the same way.
//
// It keeps the rest of Order's promises too: every task it wrote, read off
// the board afterward, in the order it wrote them, and nothing written at
// all when the order asked for already holds. An empty refs is refused the
// same way Order refuses a lone reference, with ErrNothingToOrder: "nothing
// to place" is nothing to place whichever of the two sibling methods is
// asked, and a caller using them directly — rather than through the CLI's
// own MinimumNArgs(1) — must not see the two disagree.
func (a *App) OrderFront(refs []string) ([]*task.Task, error) {
	if len(refs) == 0 {
		return nil, ErrNothingToOrder
	}

	if _, err := a.Heal(); err != nil {
		return nil, err
	}

	moving, err := a.resolveAll(refs)
	if err != nil {
		return nil, err
	}

	lead := moving[0]
	var leadParent *task.Task
	if lead.ParentID != "" {
		leadParent = a.board.Tasks[lead.ParentID]
	}

	reparenting, err := a.checkReparenting(moving, lead.ParentID, leadParent)
	if err != nil {
		return nil, err
	}

	siblings := siblingsWith(a.board, lead.ParentID, moving)
	placements, err := task.PlaceFront(siblings, moving)
	if err != nil {
		return nil, err
	}

	return a.writeOrder(moving, reparenting, lead.ParentID, lead.CatID, placements)
}

// resolveAll resolves every ref in turn, refusing the whole batch at the
// first one that names no task — the same all-or-nothing validation
// CheckMove and CheckStatus give their own callers, so a bad reference late
// in the list leaves an earlier one untouched.
//
// A ref that resolves to a task already seen earlier in refs — the same
// alias twice, or an alias and an id prefix naming the same task — is
// dropped rather than appended again: "one operation per moved task" would
// otherwise see the same task placed twice in one call to writeOrder, which
// both breaks that promise and, if the two writes disagree, leaves two
// distinct t:ord: labels on the task for the next Heal to find and report.
func (a *App) resolveAll(refs []string) ([]*task.Task, error) {
	out := make([]*task.Task, 0, len(refs))
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		t, err := a.board.Resolve(ref)
		if err != nil {
			return nil, err
		}
		if seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		out = append(out, t)
	}
	return out, nil
}

// checkReparenting validates every moving task against newParent with
// exactly checkMove's rules — whether or not it actually needs to move,
// since a task already there passes trivially — and reports which of them
// do, keyed by id, so the caller knows which Placement to fold a parent
// change into.
func (a *App) checkReparenting(moving []*task.Task, newParentID string, newParent *task.Task) (map[string]bool, error) {
	reparenting := make(map[string]bool, len(moving))
	for _, m := range moving {
		if err := a.checkMove(m, newParent); err != nil {
			return nil, err
		}
		if m.ParentID != newParentID {
			reparenting[m.ID] = true
		}
	}
	return reparenting, nil
}

// siblingsWith is parentID's sibling set — Roots, or Children[parentID] — with
// every task in moving present in it, even one not actually there yet because
// it is about to be reparented in. PlaceAfter and PlaceFront both require
// every member of moving to already be a member of the siblings they are
// given; a task pulled in from elsewhere earns that membership here, rather
// than being refused as ErrNotSibling for the very reason this command
// exists.
func siblingsWith(b *task.Board, parentID string, moving []*task.Task) []*task.Task {
	real := b.Roots
	if parentID != "" {
		real = b.Children[parentID]
	}

	out := append([]*task.Task(nil), real...)
	for _, m := range moving {
		if !memberOf(real, m.ID) {
			out = append(out, m)
		}
	}
	return out
}

// memberOf reports whether id names one of ts.
func memberOf(ts []*task.Task, id string) bool {
	for _, t := range ts {
		if t.ID == id {
			return true
		}
	}
	return false
}

// writeOrder writes the label changes one placed order needs: a reparented
// task's parent-and-category change combined, in one SetLabels call, with
// the order-key change any Placement gives it, so a task that is both pulled
// in and placed costs tasker exactly one operation against it, not two.
// rootCat is the category a task pulled out to the root takes: the root it
// is placed beside, so it stays in that group.
//
// On success it returns every task actually written, read off the board as
// it stands after the last write, in the order each was written: Placement
// order first — which is board order for a renormalised set, and the order
// moving was given otherwise — then any reparented task Placement had no key
// change for, in the order moving named it, and last the ancestors a reparent
// pulled back to the status of the work now beneath them.
//
// On a mid-run failure it returns the error alone, with a nil slice: a
// caller that threaded the partial write back through a second return value
// had no use for it — a partial write is a fact about the board, and a
// caller that wants to know what landed re-reads the board, which reports it
// more honestly than a slice carried through two layers of this call. The
// board is still reloaded before writeOrder returns, partial write or not, so
// that re-read reflects whatever actually landed. This is also what makes
// runMove and runOrder agree: both re-read and draw the board as it now
// stands before returning the error, rather than one of them inventing a
// report from a slice the other had already discarded.
func (a *App) writeOrder(moving []*task.Task, reparenting map[string]bool, newParentID, rootCat string, placements []task.Placement) ([]*task.Task, error) {
	type edit struct {
		add, remove []string
	}
	edits := make(map[string]*edit)
	get := func(id string) *edit {
		e, ok := edits[id]
		if !ok {
			e = &edit{}
			edits[id] = e
		}
		return e
	}

	for _, m := range moving {
		if !reparenting[m.ID] {
			continue
		}
		e := get(m.ID)
		if m.ParentID != "" {
			e.remove = append(e.remove, task.ParentPrefix+m.ParentID)
		}
		if newParentID != "" {
			e.add = append(e.add, task.ParentPrefix+newParentID)
			if m.Cat != "" {
				// Only a root story carries a category; a task pulled in
				// under another task no longer qualifies for the one it had.
				e.remove = append(e.remove, task.CatPrefix+m.Cat)
			}
		} else if rootCat != "" {
			// Pulled out to the root beside a story, a task joins that
			// story's category, or it would leave the group it was placed in.
			e.add = append(e.add, task.CatPrefix+rootCat)
		}
	}

	var order []string
	written := make(map[string]bool, len(placements))
	for _, p := range placements {
		e := get(p.Task.ID)
		if p.Task.Ord != "" {
			e.remove = append(e.remove, task.OrdPrefix+p.Task.Ord)
		}
		e.add = append(e.add, task.OrdPrefix+p.Ord)
		order = append(order, p.Task.ID)
		written[p.Task.ID] = true
	}
	// A reparented task Placement found no reason to re-key still needs its
	// parent label written; it is appended here, after everything Placement
	// ordered.
	for _, m := range moving {
		if reparenting[m.ID] && !written[m.ID] {
			order = append(order, m.ID)
			written[m.ID] = true
		}
	}

	if len(order) == 0 {
		return nil, nil
	}

	// The ancestors the reparented tasks join drop before anything is
	// written under them.
	var reparented []*task.Task
	for _, m := range moving {
		if reparenting[m.ID] {
			reparented = append(reparented, m)
		}
	}
	pulledIDs, err := a.pullBackUnder(newParentID, reparented)
	if err != nil {
		return nil, err
	}

	var writtenIDs []string
	var writeErr error
	for _, id := range order {
		e := edits[id]
		if err := a.repo.SetLabels(id, e.add, e.remove); err != nil {
			writeErr = err
			break
		}
		writtenIDs = append(writtenIDs, id)
	}

	// Reload runs whether or not the loop above broke early: a partial write
	// already landed in the repository, and the caller's board has to catch
	// up with it even when writeOrder itself goes on to report nothing but
	// the error.
	if err := a.Reload(); err != nil {
		if writeErr != nil {
			return nil, writeErr
		}
		return nil, err
	}
	if writeErr != nil {
		return nil, writeErr
	}
	out := make([]*task.Task, 0, len(writtenIDs)+len(pulledIDs))
	for _, id := range writtenIDs {
		out = append(out, a.board.Tasks[id])
	}
	return append(out, a.tasksByID(pulledIDs)...), nil
}
