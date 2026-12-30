package task

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Repair is one correction NewBoard made to the labels it read, recorded so
// that a later task can write the correction back to the repository instead
// of redoing it in memory on every read. Add and Remove are complete label
// strings — not values needing further assembly — because a later task
// combines them into a single write per TaskID: one label operation per
// repaired task. Message is the human-readable line a view prints; it does
// not change when Add and Remove are added alongside it.
type Repair struct {
	// TaskID is the entity repaired: a task or a category.
	TaskID string
	Add    []string
	Remove []string
	// Close asks Heal to close TaskID (a duplicate category being merged away).
	Close bool
	// Reopen asks Heal to reopen TaskID: a closed parent found over work that is not closed.
	Reopen  bool
	Message string
}

// Board is the hierarchy and sibling order built from a flat set of
// snapshots: tasks addressed by id, nested under their t:parent: links and
// ordered by their t:ord: keys.
type Board struct {
	// Tasks holds every task, addressed by id.
	Tasks map[string]*Task
	// Roots are the tasks with no (surviving) parent, sorted by (Ord, ID).
	Roots []*Task
	// Children maps a task id to its direct children, sorted by (Ord, ID).
	Children map[string][]*Task
	// Repairs is one Repair per correction NewBoard made: a reserved field
	// set twice, a dropped parent link, a broken parent cycle, a cleared
	// duplicate alias, or a filled-in missing order key.
	Repairs []Repair
	// Categories are the live categories in order: real ones by (Ord, ID),
	// then legacy ones by slug.
	Categories []*Category
	// CategoryByID addresses live and legacy categories by id.
	CategoryByID map[string]*Category
	// ClosedCategories holds the ids of deleted (closed) category bugs.
	ClosedCategories map[string]bool
	// closedNames is the name of each closed category, by id, so a story
	// still filed under one can follow a live namesake.
	closedNames map[string]string
	// Conversions are the legacy categories still needing a category bug,
	// in slug order.
	Conversions []Conversion
	// FiledUnder maps a stub id to the readable root stories whose t:cat:
	// names it, sorted (Ord, ID); those stories have CatID UnreadableGroup.
	FiledUnder map[string][]*Task
}

// NewBoard builds a Board from a flat set of snapshots. A reserved field a
// task carries twice resolves to the label added last, a t:parent: link to
// an id outside the set is dropped, a parent cycle is broken at the member
// with the greatest id, a duplicate alias is cleared from every claimant but
// the lowest-id one, an open task with no alias is given the first free one,
// and a task with no t:ord: key at all is given one that
// sorts it last among its siblings, where it already sorted; each such
// repair is recorded in Repairs, along with the label edit that would make
// it permanent.
func NewBoard(snaps []Snapshot) *Board { return NewBoardWith(snaps, nil) }

// NewBoardWith is NewBoard plus a stub task for each entity this build could
// not read. A stub is a pending root with no title, alias or order key; it
// keeps its children and is never named by a repair.
func NewBoardWith(snaps []Snapshot, unreadable []Unreadable) *Board {
	b := &Board{
		Tasks:    make(map[string]*Task, len(snaps)),
		Children: make(map[string][]*Task),
	}
	snaps = b.splitCategories(snaps)

	ids := make([]string, 0, len(snaps))
	rawLabels := make(map[string][]string, len(snaps))
	for _, s := range snaps {
		m := ParseLabels(s.Labels)
		// A reserved field set twice resolves to the label added last; the
		// losers are repaired away here, before any later pass reads the
		// winner, so that a write-back removes the exact labels that lost
		// rather than leaving one behind to be resolved again on every read.
		for _, dropped := range m.Dropped {
			b.Repairs = append(b.Repairs, Repair{
				TaskID: s.ID,
				Remove: []string{dropped},
				Message: fmt.Sprintf(
					"task %s: reserved field set more than once, dropped %s", s.ID, dropped),
			})
		}
		b.Tasks[s.ID] = &Task{
			ID:          s.ID,
			Alias:       m.Alias,
			Title:       s.Title,
			Description: s.Description,
			Status:      DeriveStatus(s.Closed, m.Status),
			ParentID:    m.Parent,
			Ord:         m.Ord,
			Cat:         m.Cat,
			Labels:      m.Labels,
			Files:       slices.Clone(m.Files),
			Cleaned:     m.Cleaned,
			From:        m.From,
			Comments:    s.Comments,
			CreatedAt:   s.CreatedAt,
		}
		sortFiles(b.Tasks[s.ID].Files)
		rawLabels[s.ID] = s.Labels
		ids = append(ids, s.ID)
	}
	for _, u := range unreadable {
		b.Tasks[u.ID] = stubOf(u)
		ids = append(ids, u.ID)
	}
	// Every later pass walks ids in sorted order so the result (which
	// repairs happen, and in what order they're reported) does not depend
	// on map iteration order.
	sort.Strings(ids)

	resolveAliasDuplicates(b, ids)
	for _, id := range ids {
		resolveFileDuplicates(b, id, rawLabels[id])
	}
	assignMissingAliases(b, ids)
	dropUnknownParents(b, ids)
	breakParentCycles(b, ids)
	nestAndSort(b, ids)
	fillMissingOrderKeys(b)
	healAheadParents(b, ids)
	dropSubtaskCategories(b, ids)
	healCategories(b)
	fillFiledUnder(b)

	return b
}

// resolveAliasDuplicates keeps an alias on the lowest-id task that claims
// it and clears it from every other claimant, recording a repair line per
// loser. ids is walked in ascending order, so the first claimant seen for
// an alias is always its lowest id.
func resolveAliasDuplicates(b *Board, ids []string) {
	holder := make(map[string]string)
	for _, id := range ids {
		t := b.Tasks[id]
		if t.Alias == "" {
			continue
		}
		if winner, ok := holder[t.Alias]; ok {
			b.Repairs = append(b.Repairs, Repair{
				TaskID: t.ID,
				Remove: []string{AliasPrefix + t.Alias},
				Message: fmt.Sprintf(
					"task %s: alias %q already held by %s, cleared", t.ID, t.Alias, winner),
			})
			t.Alias = ""
			continue
		}
		holder[t.Alias] = t.ID
	}
}

// dropUnknownParents clears a ParentID that points outside the snapshot
// set, recording a repair for each one.
func dropUnknownParents(b *Board, ids []string) {
	for _, id := range ids {
		t := b.Tasks[id]
		if t.ParentID == "" {
			continue
		}
		if _, ok := b.Tasks[t.ParentID]; !ok {
			b.Repairs = append(b.Repairs, Repair{
				TaskID: t.ID,
				Remove: []string{ParentPrefix + t.ParentID},
				Message: fmt.Sprintf(
					"task %s: parent %s does not exist, promoted to root", t.ID, t.ParentID),
			})
			t.ParentID = ""
		}
	}
}

// breakParentCycles walks each task's ancestor chain with a per-walk
// visited set (path). A node seen twice in one walk closes a cycle, which
// is broken by clearing ParentID on its greatest-id member. Once a walk
// terminates (root or a previously resolved node), every node on its path
// is marked resolved so later walks don't repeat the work.
func breakParentCycles(b *Board, ids []string) {
	resolved := make(map[string]bool, len(ids))
	for _, id := range ids {
		if resolved[id] {
			continue
		}
		var path []string
		cur := id
		for cur != "" && !resolved[cur] {
			if idx := indexOf(path, cur); idx >= 0 {
				breakCycle(b, path[idx:])
				break
			}
			path = append(path, cur)
			cur = b.Tasks[cur].ParentID
		}
		for _, p := range path {
			resolved[p] = true
		}
	}
}

// breakCycle clears ParentID on the greatest-id member of members, turning
// it into a root, and records a repair naming every member involved. worst
// is the only member that loses a label — its ParentID, not any other
// member's — so it alone is the repair's TaskID.
func breakCycle(b *Board, members []string) {
	worst := members[0]
	for _, m := range members[1:] {
		if m > worst {
			worst = m
		}
	}
	removedParent := b.Tasks[worst].ParentID
	b.Tasks[worst].ParentID = ""

	sorted := append([]string(nil), members...)
	sort.Strings(sorted)
	b.Repairs = append(b.Repairs, Repair{
		TaskID: worst,
		Remove: []string{ParentPrefix + removedParent},
		Message: fmt.Sprintf(
			"parent cycle broken among %s: %s promoted to root",
			strings.Join(sorted, ", "), worst),
	})
}

// nestAndSort places every task under its parent (or in Roots) and sorts
// each resulting sibling list by (Ord, ID).
func nestAndSort(b *Board, ids []string) {
	for _, id := range ids {
		t := b.Tasks[id]
		if t.ParentID == "" {
			b.Roots = append(b.Roots, t)
		} else {
			b.Children[t.ParentID] = append(b.Children[t.ParentID], t)
		}
	}
	sortSiblings(b.Roots)
	for _, kids := range b.Children {
		sortSiblings(kids)
	}
}

// fillMissingOrderKeys gives every task with no t:ord: key a key that sorts
// it last among its siblings, where it already sorted: sortSiblings places
// an unkeyed task after every keyed one, and breaks ties among unkeyed
// tasks by ID, so walking each already-sorted sibling list in order and
// handing the unkeyed tail ascending KeyAfter keys preserves exactly the
// order the tree is already drawn in. It runs after nestAndSort, which is
// the only point a sibling list exists to walk, and last among the repair
// passes, so its repairs are always reported after every other kind.
func fillMissingOrderKeys(b *Board) {
	fillSiblingOrderKeys(b, b.Roots)

	parentIDs := make([]string, 0, len(b.Children))
	for pid := range b.Children {
		parentIDs = append(parentIDs, pid)
	}
	sort.Strings(parentIDs)
	for _, pid := range parentIDs {
		fillSiblingOrderKeys(b, b.Children[pid])
	}
}

// fillSiblingOrderKeys walks one already-sorted sibling list and assigns
// each unkeyed task KeyAfter the greatest key seen so far in the list —
// which, because sortSiblings sorts the keyed tasks first, is the greatest
// key among its keyed siblings by the time the first unkeyed task is
// reached, and the key just assigned for every unkeyed task after that.
func fillSiblingOrderKeys(b *Board, ts []*Task) {
	var keyable []*Task // a stub never gets a key
	for _, t := range ts {
		if !t.isStub() {
			keyable = append(keyable, t)
		}
	}
	fillOrderKeys(b, "task", len(keyable),
		func(i int) (string, string) { return keyable[i].ID, keyable[i].Ord },
		func(i int, key string) { keyable[i].Ord = key })
}

// fillOrderKeys is the key repair shared by tasks and categories: over n
// already-sorted entities it gives each unkeyed one KeyAfter the greatest
// key so far, recording a repair that names the entity as noun.
func fillOrderKeys(b *Board, noun string, n int, get func(i int) (id, ord string), set func(i int, key string)) {
	greatest := ""
	for i := 0; i < n; i++ {
		id, ord := get(i)
		if ord == "" {
			key := KeyAfter(greatest)
			set(i, key)
			greatest = key
			b.Repairs = append(b.Repairs, Repair{
				TaskID: id,
				Add:    []string{OrdPrefix + key},
				Message: fmt.Sprintf(
					"%s %s: no order key, set to %s", noun, id, key),
			})
			continue
		}
		greatest = ord
	}
}

// sortSiblings sorts tasks by (Ord, ID) ascending, with an empty Ord
// sorting after any non-empty one.
func sortSiblings(ts []*Task) {
	sort.Slice(ts, func(i, j int) bool {
		return ordLess(ts[i].Ord, ts[i].ID, ts[j].Ord, ts[j].ID)
	})
}

// ordLess is the (Ord, ID) sibling order, an empty Ord sorting last.
func ordLess(oi, idI, oj, idJ string) bool {
	switch {
	case oi == "" && oj == "":
		return idI < idJ
	case oi == "":
		return false
	case oj == "":
		return true
	case oi != oj:
		return oi < oj
	default:
		return idI < idJ
	}
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// Depth returns a task's depth in the hierarchy: 1 for a root story, 2 for
// a task, 3 for a subtask, and so on. It returns 0 if id is not on the
// board.
func (b *Board) Depth(id string) int {
	t, ok := b.Tasks[id]
	if !ok {
		return 0
	}
	depth := 1
	for t.ParentID != "" {
		depth++
		t = b.Tasks[t.ParentID]
	}
	return depth
}

// Ancestors returns id's ancestor chain, nearest first and the root last.
// It is nil for a root task or an unknown id.
func (b *Board) Ancestors(id string) []*Task {
	t, ok := b.Tasks[id]
	if !ok {
		return nil
	}
	var out []*Task
	for t.ParentID != "" {
		t = b.Tasks[t.ParentID]
		out = append(out, t)
	}
	return out
}

// Descendants returns id's descendants in pre-order, excluding id itself.
func (b *Board) Descendants(id string) []*Task {
	var out []*Task
	var walk func(string)
	walk = func(id string) {
		for _, c := range b.Children[id] {
			out = append(out, c)
			walk(c.ID)
		}
	}
	walk(id)
	return out
}

// healAheadParents pulls back every parent that is further along than the
// work beneath it: a task is never ahead of its children. The target is
// in-review when the least advanced child is in review, in-progress when it
// is not. Open parents behind their work (pending, in-progress) are left
// alone; parents never close by themselves.
//
// Parents are judged deepest first, so a parent is settled before the one
// above it looks at it, whatever the ids.
func healAheadParents(b *Board, ids []string) {
	order := slices.Clone(ids)
	slices.SortStableFunc(order, func(x, y string) int { return b.Depth(y) - b.Depth(x) })

	for _, id := range order {
		t := b.Tasks[id]
		children := b.Children[id]
		if len(children) == 0 || t.isStub() {
			continue
		}
		least := children[0].Status.Rank()
		for _, c := range children[1:] {
			least = min(least, c.Status.Rank())
		}
		if t.Status.Rank() <= least {
			continue
		}
		to := StatusInProgress
		if least == 1 {
			to = StatusInReview
		}
		_, label := StatusLabel(to)
		action := "set to"
		if t.Status.Closed() {
			action = "reopened and set to"
		}
		b.Repairs = append(b.Repairs, Repair{
			TaskID:  id,
			Add:     []string{StatusPrefix + label},
			Remove:  StatusLabelsExcept(label),
			Reopen:  t.Status.Closed(),
			Message: fmt.Sprintf("task %s: is ahead of the work beneath it, %s %s", id, action, to),
		})
		t.Status = to
	}
}
