package app

import (
	"errors"

	"github.com/greendwin/tasker/internal/task"
)

// ErrNothingToOrder reports an order with nothing to place: a lone reference
// is not an instruction, because there is nothing to group it after and
// --front was not given either.
var ErrNothingToOrder = errors.New("tasker: name a task to place after the anchor, or use --front")

// Order groups movedRefs, in the order given, directly after the task named
// by anchorRef among its siblings.
//
// A moved task that is not already a sibling of the anchor is reparented
// under the anchor's own parent first — the same depth and cycle rules
// CheckMove applies, and the same dropped category a root story loses once it
// is no longer one — folded into the one SetLabels call that also carries its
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

	return a.writeOrder(moving, reparenting, anchor.ParentID, placements)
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
// all when the order asked for already holds.
func (a *App) OrderFront(refs []string) ([]*task.Task, error) {
	if len(refs) == 0 {
		return nil, nil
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

	return a.writeOrder(moving, reparenting, lead.ParentID, placements)
}

// resolveAll resolves every ref in turn, refusing the whole batch at the
// first one that names no task — the same all-or-nothing validation
// CheckMove and CheckStatus give their own callers, so a bad reference late
// in the list leaves an earlier one untouched.
func (a *App) resolveAll(refs []string) ([]*task.Task, error) {
	out := make([]*task.Task, 0, len(refs))
	for _, ref := range refs {
		t, err := a.board.Resolve(ref)
		if err != nil {
			return nil, err
		}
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
//
// It returns every task actually written, read off the board as it stands
// after the last write, in the order each was written: Placement order
// first — which is board order for a renormalised set, and the order moving
// was given otherwise — then any reparented task Placement had no key change
// for, in the order moving named it.
func (a *App) writeOrder(moving []*task.Task, reparenting map[string]bool, newParentID string, placements []task.Placement) ([]*task.Task, error) {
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

	if err := a.Reload(); err != nil {
		if writeErr != nil {
			return nil, writeErr
		}
		return nil, err
	}

	out := make([]*task.Task, 0, len(writtenIDs))
	for _, id := range writtenIDs {
		out = append(out, a.board.Tasks[id])
	}
	return out, writeErr
}
