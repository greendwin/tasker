package tui

import (
	"slices"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// visibleSiblings returns the tasks that share t's parent and have a line in
// the tree, in tree order, t included. Root stories must also share t's
// category, because a category is only a grouping over the one root sequence
// and a story must not jump into another group; stories filed under a stub
// are siblings only under the same stub (CatToWrite), and a stub is no one's
// sibling. Hidden siblings (closed tasks, folded rows) are left out, so a
// move is always visible.
func (m *Model) visibleSiblings(t *task.Task) []*task.Task {
	b := m.src.Board()
	var out []*task.Task
	for _, l := range m.lines {
		if l.TaskID == "" {
			continue
		}
		s := b.Tasks[l.TaskID]
		if s == nil || s.Unreadable != nil || s.ParentID != t.ParentID {
			continue
		}
		if t.ParentID == "" && s.CatToWrite() != t.CatToWrite() {
			continue
		}
		out = append(out, s)
	}
	return out
}

// siblingTargets reports whether every target is a visible sibling of the
// first (see visibleSiblings), so that reorder can move them.
func (m *Model) siblingTargets(targets []*task.Task) bool {
	if len(targets) == 0 {
		return false
	}
	sibs := m.visibleSiblings(targets[0])
	for _, t := range targets {
		if !slices.ContainsFunc(sibs, func(s *task.Task) bool { return s.ID == t.ID }) {
			return false
		}
	}
	return true
}

// reorder moves the targets one visible sibling down or up with a single
// Source call. The targets gather into one block, in tree order. Marks are
// kept, whether the write worked or not, so that the key can be repeated.
// At an edge nothing is written and nothing is said. Marks win over the
// cursor: with rows marked, J and K on a category header order the marked
// rows, not the category.
func (m *Model) reorder(down bool) {
	targets := m.targets()
	if len(targets) == 0 {
		if m.isHeader(m.cursorLine()) {
			m.reorderCategory(down)
		}
		return
	}
	if m.refuseStubs(targets...) {
		return
	}
	if !m.siblingTargets(targets) {
		m.setStatus("marked tasks are not siblings", true)
		return
	}
	sibs := m.visibleSiblings(targets[0])
	isTarget := make(map[string]bool, len(targets))
	for _, t := range targets {
		isTarget[t.ID] = true
	}
	index := make(map[string]int, len(sibs))
	for i, s := range sibs {
		index[s.ID] = i
	}
	refs := make([]string, len(targets))
	for i, t := range targets {
		refs[i] = t.ID
	}

	first, last := index[targets[0].ID], index[targets[len(targets)-1].ID]
	// anchorID is the sibling the targets go after, "" for the front.
	var anchorID string
	if down {
		anchor := -1
		for i := last + 1; i < len(sibs); i++ {
			if !isTarget[sibs[i].ID] {
				anchor = i
				break
			}
		}
		if anchor < 0 {
			return
		}
		anchorID = sibs[anchor].ID
	} else {
		p := -1
		for i := first - 1; i >= 0; i-- {
			if !isTarget[sibs[i].ID] {
				p = i
				break
			}
		}
		if p < 0 {
			return
		}
		pp := -1
		for i := p - 1; i >= 0; i-- {
			if !isTarget[sibs[i].ID] {
				pp = i
				break
			}
		}
		if pp >= 0 {
			anchorID = sibs[pp].ID
		}
	}
	var landed []*task.Task
	err := m.command(func() (render.Summary, error) {
		summary := render.Summary{Verb: "order", Named: m.tasksByID(refs), Target: "first"}
		var err error
		if anchorID == "" {
			landed, err = m.src.OrderFront(refs)
			return summary, err
		}
		// The heal may have reloaded the board, and another process may have
		// removed the anchor: name it by its short id then.
		summary.Target = "after " + anchorID[:7]
		if anchor := m.src.Board().Tasks[anchorID]; anchor != nil {
			summary.Target = "after " + render.HeaderRef(anchor)
		}
		landed, err = m.src.Order(anchorID, refs)
		return summary, err
	})
	m.rebuild()
	if err != nil {
		m.setError(err)
		m.reportLanded(err, landed)
	}
}
