// This file is the part of a revert that takes tasks and categories off the
// board and brings them back: what the step created, and what it removed or
// closed.
package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
)

// What was done to a new task or category in place of removing it.
const (
	insteadHasSubtasks   = "cancelled, it has subtasks"
	insteadCancelPushed  = "cancelled, it is already pushed"
	insteadCancelChanged = "cancelled, it has changed since"
	insteadClosePushed   = "closed, it is already pushed"
	insteadCloseChanged  = "closed, it has changed since"
)

// restoreWrite brings one removed task or category back, with the labels that
// give a task another alias when its own is taken.
type restoreWrite struct {
	id, head    string
	add, remove []string
}

// aliasWrite changes the alias of one task and nothing else, "" being none.
type aliasWrite struct{ id, from, to string }

func isCategory(s task.Snapshot) bool {
	return task.ParseLabels(s.Labels).Kind == task.KindCategory
}

// alone is the plan that leaves the whole step alone, because of id.
func (p *revertPlan) alone(id, reason string) *revertPlan {
	q := newRevertPlan(p.a, p.step)
	q.left.leave(id, reason)
	return q
}

// planReopen plans to open the category c closed, s being how it is stored
// now, unless another has its name: the board's repair would merge the two.
func (p *revertPlan) planReopen(c task.TaskChange, s task.Snapshot) {
	name := s.Title
	if name == c.After.Title {
		name = c.Before.Title
	}
	if p.a.liveCategoryNamed(name, nil) != nil {
		p.left.leave(c.ID, task.LeftNameTaken)
		return
	}
	p.reopened = append(p.reopened, c.ID)
	p.cats[c.ID] = true
}

// planRestores plans to bring back what the step removed, and puts the tasks
// in the tree. One that is on the board again is passed over.
func (p *revertPlan) planRestores() error {
	tasks := map[string]*task.Task{} // yet to be planned
	heads := map[string]string{}
	for _, r := range p.step.Removed {
		now, err := p.a.repo.Head(r.ID)
		if err != nil {
			return err
		}
		if now != "" {
			continue
		}
		s, err := p.a.repo.SnapshotAt(r.ID, r.Head)
		if err != nil {
			return err
		}
		if isCategory(s) {
			p.categories[r.ID] = true
			if !s.Closed && p.a.liveCategoryNamed(s.Title, nil) != nil {
				p.left.leave(r.ID, task.LeftNameTaken)
				continue
			}
			p.restored = append(p.restored, &restoreWrite{id: r.ID, head: r.Head})
			p.cats[r.ID] = !s.Closed
			continue
		}
		m := task.ParseLabels(s.Labels)
		heads[r.ID] = r.Head
		tasks[r.ID] = &task.Task{
			ID: r.ID, Status: task.DeriveStatus(s.Closed, m.Status), CreatedAt: s.CreatedAt,
			Alias: m.Alias, ParentID: m.Parent, Cat: m.Cat, CatID: m.Cat, Ord: m.Ord,
		}
	}
	// A task is planned after the parent that comes back with it.
	for len(tasks) > 0 {
		before := len(tasks)
		for _, r := range p.step.Removed {
			t := tasks[r.ID]
			if t == nil || tasks[t.ParentID] != nil {
				continue
			}
			delete(tasks, t.ID)
			if reason := p.goneFrom(place{parent: t.ParentID, cat: t.Cat}); reason != "" {
				p.left.leave(t.ID, reason)
				continue
			}
			p.tree.Tasks[t.ID] = t
			p.stored[t.ID] = t.Status
			p.restored = append(p.restored, &restoreWrite{id: t.ID, head: heads[t.ID]})
		}
		if len(tasks) == before { // each beneath the other
			for id := range tasks {
				p.left.leave(id, task.LeftNoParent)
			}
			break
		}
	}
	return nil
}

// planCreated plans to take what the step created off the board, on the tree
// with the moves made. A task as it was created is removed. One with subtasks,
// or that a remote holds, or that was changed or commented on, is cancelled; a
// category is closed likewise. An id returned with a reason was worked on
// since: the whole step is to be left alone.
//
// What is cancelled or closed already, by another or by a try that failed
// further on, needs no write, but is still there: it goes in settled, with
// the reason a cancel would have now.
func (p *revertPlan) planCreated(over int) (id, reason string, err error) {
	var tasks, cats []task.TaskChange
	for _, c := range p.step.Changes {
		switch {
		case !c.Created:
		case c.After.Category:
			cats = append(cats, c)
		case p.tree.Tasks[c.ID] == nil: // gone while the step was read
			return c.ID, task.LeftChanged, nil
		default:
			tasks = append(tasks, c)
		}
	}
	// Deepest first, so that a task whose subtasks all go has none.
	slices.SortStableFunc(tasks, func(x, y task.TaskChange) int { return p.tree.Depth(y.ID) - p.tree.Depth(x.ID) })

	open := 0
	for _, c := range tasks {
		n, err := p.look(c)
		if err != nil {
			return "", "", err
		}
		t := p.tree.Tasks[c.ID]
		t.Status = n.status
		p.stored[c.ID] = n.status
		cancelled := n.status == task.StatusCancelled && n.status != c.After.Status
		if n.status != c.After.Status && !cancelled && !n.cancelling {
			return c.ID, task.LeftChanged, nil
		}
		p.settled[c.ID] = cancelled
		subs := p.tree.Descendants(c.ID)
		switch {
		case len(subs) > 0:
			for _, d := range subs {
				if !d.Status.Closed() {
					open++
					p.forced = append(p.forced, d.ID)
					p.cancel(d)
				}
			}
			p.instead.leave(c.ID, insteadHasSubtasks)
		case n.pushed:
			p.instead.leave(c.ID, insteadCancelPushed)
		case n.changed || cancelled || n.cancelling:
			p.instead.leave(c.ID, insteadCancelChanged)
		default:
			delete(p.tree.Tasks, c.ID)
			p.tree.Children[t.ParentID] = slices.DeleteFunc(p.tree.Children[t.ParentID],
				func(s *task.Task) bool { return s.ID == c.ID })
			p.removed = append(p.removed, gitbug.Removal{ID: c.ID, Head: n.head})
			continue
		}
		p.cancel(t)
	}

	for _, c := range cats {
		n, err := p.look(c)
		if err != nil {
			return "", "", err
		}
		closed := n.status.Closed() && !c.After.Status.Closed()
		p.settled[c.ID] = closed
		switch {
		case !closed && p.hasStories(c.ID):
			return c.ID, task.LeftStories, nil
		case n.pushed:
			p.instead.leave(c.ID, insteadClosePushed)
		case n.changed || closed:
			p.instead.leave(c.ID, insteadCloseChanged)
		default:
			p.removed = append(p.removed, gitbug.Removal{ID: c.ID, Head: n.head})
			continue
		}
		if !closed {
			p.closed = append(p.closed, c.ID)
		}
	}

	if open > over {
		created := make([]string, len(tasks))
		for i, c := range tasks {
			created[i] = c.ID
		}
		return "", "", fmt.Errorf("%w: %w", ErrNeedsForce, &task.OpenSubtasksError{Open: open, New: created})
	}
	return "", "", nil
}

// newNow is how something the step created reads now, at head.
type newNow struct {
	head            string
	status          task.Status
	pushed, changed bool
	// cancelling is an open task with the label of a cancelled one: a cancel
	// writes that first, and this one stopped before it closed the task. The
	// status the task had is lost.
	cancelling bool
}

// look compares what c created with how it is now. Alias and order do not
// count as changes: other actions shift them. The head is taken first, so a
// removal at it cannot drop what was not looked at.
func (p *revertPlan) look(c task.TaskChange) (n newNow, err error) {
	repo := p.a.repo
	if n.head, err = repo.Head(c.ID); err != nil {
		return n, err
	}
	s, err := repo.SnapshotAt(c.ID, n.head)
	if err != nil {
		return n, err
	}
	if n.pushed, err = repo.Pushed(c.ID); err != nil {
		return n, err
	}
	m := task.ParseLabels(s.Labels)
	n.status = task.DeriveStatus(s.Closed, m.Status)
	n.cancelling = !s.Closed && m.Status == task.StatusCancelled.String()
	n.changed = s.Title != c.After.Title || s.Description != c.After.Description ||
		m.Parent != c.After.ParentID || m.Cat != c.After.Cat ||
		!slices.Equal(m.Labels, c.LabelsAdded) || len(s.Comments) != c.Comments ||
		!slices.Equal(storedImages(s, func(task.Image) bool { return true }), c.ImagesAdded)
	return n, nil
}

// cancel plans to cancel t, if it is not.
func (p *revertPlan) cancel(t *task.Task) {
	if t.Status == task.StatusCancelled {
		return
	}
	t.Status = task.StatusCancelled
	p.ahead = append(p.ahead, change{task: t, to: t.Status})
}

// hasStories reports whether the revert leaves stories in the category.
func (p *revertPlan) hasStories(cat string) bool {
	for _, t := range p.tree.Tasks {
		if t.ParentID == "" && t.CatID == cat {
			return true
		}
	}
	return false
}

// planAliases plans who holds which alias, pulled being the statuses the tree
// does not show. An alias is reused by design, so one that cannot come back is
// no reason to say anything. A task that stays open keeps its alias: a heal
// would only give another.
func (p *revertPlan) planAliases(pulled map[string]task.Status) {
	fields := map[string]*fieldWrite{}
	for _, f := range p.fields {
		fields[f.id] = f
	}
	var back []task.TaskChange // had another alias before, and may get it back
	for _, c := range p.step.Changes {
		t, before, after := p.tree.Tasks[c.ID], c.Before.Alias, c.After.Alias
		if t == nil || fields[c.ID] == nil || before == after || t.Alias != after {
			continue
		}
		if before != "" {
			back = append(back, c)
			continue
		}
		s, ok := pulled[c.ID]
		if !ok {
			s = t.Status
		}
		switch now := p.a.board.Tasks[c.ID]; {
		case !s.Closed():
		case now != nil && now.Status.Closed():
			p.frees = append(p.frees, aliasWrite{id: c.ID, from: after})
			t.Alias = ""
		default: // an open task needs it until it is closed
			fields[c.ID].dropAlias = after
		}
	}

	for _, w := range p.restored {
		t := p.tree.Tasks[w.id]
		if t == nil || t.Alias == "" || !p.aliasHeld(t.Alias, t) {
			continue
		}
		old := t.Alias
		t.Alias = ""
		// With only a closed task's to reclaim, it goes without: the heal
		// gives an open one a free alias of three characters.
		if alias, from, err := p.tree.AllocateAlias(p.a.rand); err == nil && from == nil {
			t.Alias = alias
		}
		swap(&w.add, &w.remove, task.AliasPrefix, old, t.Alias)
	}

	for _, c := range back {
		before, after := c.Before.Alias, c.After.Alias
		if p.aliasHeld(before, nil) {
			continue
		}
		if slices.ContainsFunc(p.removed, func(r gitbug.Removal) bool {
			t := p.a.board.Tasks[r.ID]
			return t != nil && t.Alias == before
		}) {
			p.gives = append(p.gives, aliasWrite{id: c.ID, from: after, to: before})
			continue
		}
		f := fields[c.ID]
		swap(&f.add, &f.remove, task.AliasPrefix, after, before)
	}
}

// aliasHeld reports whether a task in the tree other than except has alias.
func (p *revertPlan) aliasHeld(alias string, except *task.Task) bool {
	for _, t := range p.tree.Tasks {
		if t != except && t.Alias == alias {
			return true
		}
	}
	return false
}

func (p *revertPlan) writeRestore(w *restoreWrite) error {
	return p.try(w.id, p.landed, func() error {
		return p.a.place(w.id, func() error { return p.a.repo.Restore(w.id, w.head, w.add, w.remove) })
	})
}

// writeClosed closes or opens a category.
func (p *revertPlan) writeClosed(id string, closed bool) error {
	return p.try(id, p.landed, func() error { return p.a.repo.SetClosed(id, closed) })
}

// writeAlias changes a task's alias. When another gave the task one since the
// plan, it keeps that, and nothing is written: an alias is no reason to fail.
func (p *revertPlan) writeAlias(w aliasWrite) error {
	var e gitbug.Edit
	swap(&e.Add, &e.Remove, task.AliasPrefix, w.from, w.to)
	err := p.try(w.id, p.landed, func() error {
		return p.a.repo.EditIf(w.id, e, func(now task.Snapshot) bool { return onlyAlias(now, w.from) })
	})
	if errors.Is(err, gitbug.ErrWrittenSince) {
		return nil
	}
	return err
}

// onlyAlias reports whether alias is all the aliases stored on a task, "" for
// none.
func onlyAlias(now task.Snapshot, alias string) bool {
	has := alias == ""
	for _, l := range now.Labels {
		if a, ok := strings.CutPrefix(l, task.AliasPrefix); ok {
			if a != alias {
				return false
			}
			has = true
		}
	}
	return has
}
