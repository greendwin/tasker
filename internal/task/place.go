package task

import "errors"

// Placement is one task's new t:ord: key. PlaceAfter and PlaceFront return
// one per task whose key must actually change, so that a caller writing
// each Placement as a SetLabels call performs exactly as many operations as
// are needed and none at all for a no-op move.
type Placement struct {
	Task *Task
	Ord  string
}

// ErrNotSibling is returned when anchor or one of moving is not present in
// siblings, or when anchor is itself one of moving — placing a task after
// itself has no meaning.
var ErrNotSibling = errors.New("task: not a member of the sibling set")

// PlaceAfter returns the key changes needed so that moving, in the order
// given, sorts directly after anchor among siblings — leaving every other
// sibling's key untouched when that is possible.
//
// siblings must be a sibling set in board order, as sortSiblings leaves it:
// what Board.Children[id] or Board.Roots holds. anchor and every task in
// moving must be members of it.
//
// The target order is siblings with moving removed and then spliced back in
// immediately after anchor, in the order given. Each moved task is assigned
// a key with KeyBetween its two neighbours in that target order — never a
// moved task's own old key: a neighbour still being moved contributes
// nothing to where the chain should land, so it is removed from siblings
// before any neighbour is looked up, not merely skipped past in place.
// Everyone outside moving keeps their key, since the target order never
// changes a non-moved task's neighbours.
//
// anchor itself needs a key to place anything after it: an anchor with an
// empty Ord — a plain `git bug` task with no t:ord: label — sorts after
// every keyed sibling regardless of what key a moved task is given, so
// there is no key that would make a moved task sort after it. That case,
// and the case where KeyBetween refuses partway through the chain (most
// often because two siblings already share a key, which is what concurrent
// inserts from two worktrees produce), are both answered the same way:
// discard any partial result and renormalise the whole target order with
// SpreadKeys, returning a placement for every sibling whose key changes.
//
// When the target order is already the order siblings sort in (every one
// keyed, keys strictly ascending), it returns no placements, whatever keys
// the chain would have chosen.
func PlaceAfter(siblings []*Task, anchor *Task, moving []*Task) ([]Placement, error) {
	if !containsID(siblings, anchor.ID) || containsID(moving, anchor.ID) {
		return nil, ErrNotSibling
	}
	if err := checkMembership(siblings, moving); err != nil {
		return nil, err
	}

	nonMoving := without(siblings, moving)
	anchorIdx := indexByID(nonMoving, anchor.ID)
	target := splice(nonMoving, anchorIdx+1, moving)
	if orderHolds(siblings, target) {
		return nil, nil
	}

	lower := anchor.Ord
	var upper string
	if anchorIdx+1 < len(nonMoving) {
		upper = nonMoving[anchorIdx+1].Ord
	}

	// An anchor with no key of its own cannot be placed "after": see the
	// doc comment above.
	if lower == "" {
		return renormalise(target), nil
	}

	placements, ok := assignChain(moving, lower, upper)
	if !ok {
		return renormalise(target), nil
	}
	return placements, nil
}

// PlaceFront returns the key changes needed so that moving, in the order
// given, leads siblings — sorts before every other sibling. It follows the
// same target-order, assign-or-renormalise approach as PlaceAfter, with
// moving spliced at the very front instead of after an anchor and so no
// lower bound on the first key. Like PlaceAfter, it returns no placements
// when the target order already holds.
func PlaceFront(siblings []*Task, moving []*Task) ([]Placement, error) {
	if err := checkMembership(siblings, moving); err != nil {
		return nil, err
	}

	nonMoving := without(siblings, moving)
	target := splice(nonMoving, 0, moving)
	if orderHolds(siblings, target) {
		return nil, nil
	}

	var upper string
	if len(nonMoving) > 0 {
		upper = nonMoving[0].Ord
	}

	placements, ok := assignChain(moving, "", upper)
	if !ok {
		return renormalise(target), nil
	}
	return placements, nil
}

// assignChain gives each task in moving, in order, a key with KeyBetween
// the previous one just assigned (starting from lower) and the fixed upper
// bound — the key of whichever non-moved sibling follows the whole moved
// block, or "" when none does. Sharing that one upper bound across the
// whole chain, rather than looking ahead to the next moved task, is what
// keeps the assigned keys ascending in the order moving was given. It
// returns ok == false the moment a KeyBetween refuses, discarding whatever
// it had assigned so far — the caller renormalises instead.
func assignChain(moving []*Task, lower, upper string) ([]Placement, bool) {
	var placements []Placement
	prev := lower
	for _, m := range moving {
		key, ok := KeyBetween(prev, upper)
		if !ok {
			return nil, false
		}
		if key != m.Ord {
			placements = append(placements, Placement{Task: m, Ord: key})
		}
		prev = key
	}
	return placements, true
}

// orderHolds reports whether target is the order siblings already sort in:
// the same tasks in the same places, every one keyed, the keys strictly
// ascending. Such an order needs no key written, whatever keys the chain
// would have chosen: a lone sibling is first already, and a task already
// right after its anchor stays there.
func orderHolds(siblings, target []*Task) bool {
	if len(siblings) != len(target) {
		return false
	}
	for i, s := range siblings {
		if s.ID != target[i].ID || s.Ord == "" || (i > 0 && siblings[i-1].Ord >= s.Ord) {
			return false
		}
	}
	return true
}

// renormalise assigns SpreadKeys(len(target)) across target in order,
// returning a placement for every task whose key actually changes.
func renormalise(target []*Task) []Placement {
	keys := SpreadKeys(len(target))
	var placements []Placement
	for i, t := range target {
		if t.Ord != keys[i] {
			placements = append(placements, Placement{Task: t, Ord: keys[i]})
		}
	}
	return placements
}

// checkMembership returns ErrNotSibling if any task in moving is not
// present in siblings.
func checkMembership(siblings, moving []*Task) error {
	for _, m := range moving {
		if !containsID(siblings, m.ID) {
			return ErrNotSibling
		}
	}
	return nil
}

// containsID reports whether id names one of ts.
func containsID(ts []*Task, id string) bool {
	return indexByID(ts, id) >= 0
}

// indexByID returns the index of the task with the given id in ts, or -1.
func indexByID(ts []*Task, id string) int {
	for i, t := range ts {
		if t.ID == id {
			return i
		}
	}
	return -1
}

// without returns siblings with every task present in moving (by id)
// removed, preserving order.
func without(siblings, moving []*Task) []*Task {
	skip := make(map[string]bool, len(moving))
	for _, m := range moving {
		skip[m.ID] = true
	}
	out := make([]*Task, 0, len(siblings))
	for _, s := range siblings {
		if !skip[s.ID] {
			out = append(out, s)
		}
	}
	return out
}

// splice returns base with ins inserted starting at index at.
func splice(base []*Task, at int, ins []*Task) []*Task {
	out := make([]*Task, 0, len(base)+len(ins))
	out = append(out, base[:at]...)
	out = append(out, ins...)
	out = append(out, base[at:]...)
	return out
}
