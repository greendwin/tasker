package tui

import "github.com/greendwin/tasker/internal/task"

// visibleSiblings returns the tasks that share t's parent and have a line in
// the tree, in tree order, t included. Root stories must also share t's
// category, because a category is only a grouping over the one root sequence
// and a story must not jump into another group. Hidden siblings (closed
// tasks, folded rows) are left out, so a move is always visible.
func (m *Model) visibleSiblings(t *task.Task) []*task.Task {
	b := m.src.Board()
	var out []*task.Task
	for _, l := range m.lines {
		if l.TaskID == "" {
			continue
		}
		s := b.Tasks[l.TaskID]
		if s == nil || s.ParentID != t.ParentID {
			continue
		}
		if t.ParentID == "" && s.CatID != t.CatID {
			continue
		}
		out = append(out, s)
	}
	return out
}

// reorder moves the targets one visible sibling down or up with a single
// Source call. The targets gather into one block, in tree order. Marks are
// kept, whether the write worked or not, so that the key can be repeated.
// At an edge nothing is written and nothing is said.
func (m *Model) reorder(down bool) {
	targets := m.targets()
	if len(targets) == 0 {
		if m.isHeader(m.cursorLine()) {
			m.reorderCategory(down)
		}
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
	for _, t := range targets {
		if _, ok := index[t.ID]; !ok {
			m.setStatus("marked tasks are not siblings", true)
			return
		}
	}
	refs := make([]string, len(targets))
	for i, t := range targets {
		refs[i] = t.ID
	}

	first, last := index[targets[0].ID], index[targets[len(targets)-1].ID]
	var err error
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
		_, err = m.src.Order(sibs[anchor].ID, refs)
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
		if pp < 0 {
			_, err = m.src.OrderFront(refs)
		} else {
			_, err = m.src.Order(sibs[pp].ID, refs)
		}
	}
	m.rebuild()
	if err != nil {
		m.setError(err)
	}
}
