// This file puts back what a command changed: the TUI's undo, and its redo,
// which is the revert of the undo's own step.
package app

import (
	"fmt"
	"slices"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
)

// LastStep is the step the last Command made; no Commits when fn wrote nothing.
// The heal before fn is not in it. Set also when fn failed.
func (a *App) LastStep() task.Step { return a.lastStep }

// Revert puts back what step changed. It is called inside Command.
//
// Each field is judged on its own: one still as the step left it is put back,
// one that already reads as before is skipped, and any other was changed
// since and stays. Everything is planned before the first write. What landed
// is returned next to an error too; after an ErrReadBack it is complete.
//
// A task the step created or removed gives nothing yet, and so force, which
// is for cancelling a new task with open subtasks, is not looked at.
func (a *App) Revert(step task.Step, force bool) (*task.Reverted, error) {
	// Another process may have written since the last load, and its writes
	// must read as changed since.
	if err := a.Reload(); err != nil {
		return &task.Reverted{}, err
	}
	if _, err := a.Heal(); err != nil {
		return &task.Reverted{}, err
	}
	did, err := a.repo.ReadStep(step.Commits)
	if err != nil {
		return &task.Reverted{}, err
	}
	return a.planRevert(did).write()
}

// revertPlan is what a revert will write, and what it leaves alone.
type revertPlan struct {
	a    *App
	step gitbug.Step
	// tree is the tasks at the places and statuses the revert gives them; only
	// the parents, the children and the statuses in it are kept up.
	tree   *task.Board
	fields []*fieldWrite
	back   []change          // statuses lowered, shallowest first, pulled included
	ahead  []change          // statuses raised, deepest first
	pulled []change          // the parents pulled back, nearest first
	left   map[string]string // why each id was left alone
}

// fieldWrite is what to put back on one task or category, all but the status.
type fieldWrite struct {
	id                 string
	title, description *string
	add, remove        []string // labels, the place's and the alias's too
	from, to           place
}

// place is where a task stands; for a category only ord is set.
type place struct{ parent, cat, ord string }

// planRevert plans every write against the healed board.
func (a *App) planRevert(step gitbug.Step) *revertPlan {
	p := &revertPlan{a: a, step: step, left: map[string]string{}}
	p.tree = &task.Board{Tasks: make(map[string]*task.Task, len(a.board.Tasks))}
	for id, t := range a.board.Tasks {
		c := *t
		p.tree.Tasks[id] = &c
	}
	snaps := make(map[string]task.Snapshot, len(a.snaps))
	for _, s := range a.snaps {
		snaps[s.ID] = s
	}

	statuses := map[string]task.Status{}
	for _, c := range step.Changes {
		if c.Created {
			continue
		}
		s := snaps[c.ID]
		t, cat := p.tree.Tasks[c.ID], a.board.CategoryByID[c.ID]
		if s.ID == "" || t == nil && cat == nil { // gone, a closed category included
			p.leave(c.ID, task.LeftChanged)
			continue
		}
		p.planFields(c, s)
		// A category has no status here: closing one is taking it off the board.
		if t != nil && restores(p, c.ID, c.Before.Status, c.After.Status, t.Status) {
			statuses[c.ID] = c.Before.Status
		}
	}
	for _, id := range step.Missing {
		p.leave(id, task.LeftChanged)
	}

	p.dropLoops()
	p.tree.Children = map[string][]*task.Task{}
	for _, t := range p.tree.Tasks {
		if t.ParentID != "" {
			p.tree.Children[t.ParentID] = append(p.tree.Children[t.ParentID], t)
		}
	}
	p.planStatuses(statuses)
	return p
}

// leave notes why id is left alone; the first reason stays.
func (p *revertPlan) leave(id, reason string) {
	if _, ok := p.left[id]; !ok {
		p.left[id] = reason
	}
}

// restores tells whether one field of id is to be put back: the step changed
// it, and it still reads as the step left it. One that reads neither so nor
// as before was changed since, which it notes.
func restores[T comparable](p *revertPlan, id string, before, after, now T) bool {
	if before == after || now == before {
		return false
	}
	if now != after {
		p.leave(id, task.LeftChanged)
		return false
	}
	return true
}

// planFields plans all but the status of the task or category c changed, s
// being how it is stored now.
func (p *revertPlan) planFields(c task.TaskChange, s task.Snapshot) {
	now := task.ParseLabels(s.Labels)
	f := &fieldWrite{id: c.ID, from: place{now.Parent, now.Cat, now.Ord}}
	f.to = f.from

	if restores(p, c.ID, c.Before.Title, c.After.Title, s.Title) {
		if cat := p.a.board.CategoryByID[c.ID]; cat != nil && p.a.liveCategoryNamed(c.Before.Title, cat) != nil {
			p.leave(c.ID, task.LeftNameTaken)
		} else {
			f.title = &c.Before.Title
		}
	}
	if restores(p, c.ID, c.Before.Description, c.After.Description, s.Description) {
		f.description = &c.Before.Description
	}
	for _, l := range c.LabelsRemoved {
		if !slices.Contains(now.Labels, l) {
			f.add = append(f.add, l)
		}
	}
	for _, l := range c.LabelsAdded {
		if slices.Contains(now.Labels, l) {
			f.remove = append(f.remove, l)
		}
	}

	// An alias is reused by design, so one that cannot come back is no
	// reason to say anything.
	if before, after := c.Before.Alias, c.After.Alias; before != after && now.Alias == after && !p.aliasHeld(before) {
		f.swap(task.AliasPrefix, after, before)
	}

	p.planPlace(f, c)
	p.fields = append(p.fields, f)
}

// aliasHeld reports whether a task on the board has alias; none has "".
func (p *revertPlan) aliasHeld(alias string) bool {
	if alias == "" {
		return false
	}
	for _, t := range p.tree.Tasks {
		if t.Alias == alias {
			return true
		}
	}
	return false
}

// planPlace plans the way back to where c found the task. A step that changed
// the parent or the category is judged on those alone, and the old order key
// comes back with them; one that changed only the order is judged on all.
func (p *revertPlan) planPlace(f *fieldWrite, c task.TaskChange) {
	before := place{c.Before.ParentID, c.Before.Cat, c.Before.Ord}
	after := place{c.After.ParentID, c.After.Cat, c.After.Ord}
	b, a, now := before, after, f.from
	moved := b.parent != a.parent || b.cat != a.cat
	if moved {
		b.ord, a.ord, now.ord = "", "", ""
	}
	if !restores(p, c.ID, b, a, now) {
		return
	}
	if reason := p.a.goneFrom(before); moved && reason != "" {
		p.leave(c.ID, reason)
		return
	}
	f.to = before
	if before.ord == "" {
		f.to.ord = f.from.ord // a key is never missing for long
	}
	if t := p.tree.Tasks[c.ID]; t != nil {
		t.ParentID = before.parent
	}
}

// goneFrom is why nothing can be put at to any more: its parent, or its
// category, is off the board or cannot be read. "" when both are there.
func (a *App) goneFrom(to place) string {
	id := to.parent
	if id == "" {
		id = to.cat
	}
	if id == "" || a.board.CategoryByID[id] != nil {
		return ""
	}
	t := a.board.Tasks[id]
	switch {
	case t == nil:
		return task.LeftNoParent
	case t.Unreadable != nil:
		return task.LeftChanged
	}
	return ""
}

// dropLoops leaves alone the moves that would put a task beneath itself. They
// are judged together, as the step may have turned a whole chain around. The
// board has no loop now, so each one has a planned move in it.
func (p *revertPlan) dropLoops() {
	for again := true; again; {
		again = false
		for _, f := range p.fields {
			if f.to.parent == f.from.parent || !p.beneathItself(f.id) {
				continue
			}
			f.to = f.from
			p.tree.Tasks[f.id].ParentID = f.from.parent
			p.leave(f.id, task.LeftChanged)
			again = true
		}
	}
}

func (p *revertPlan) beneathItself(id string) bool {
	seen := map[string]bool{}
	for at := p.tree.Tasks[id].ParentID; at != "" && !seen[at]; at = p.tree.Tasks[at].ParentID {
		if at == id {
			return true
		}
		seen[at] = true
	}
	return false
}

// planStatuses plans the statuses to put back, on the tree with the moves
// made, and the parents that reopened or newly placed work pulls back.
//
// They are settled deepest first: a status that would be ahead of a subtask
// is left alone, and the tasks above must see it as it stays.
func (p *revertPlan) planStatuses(to map[string]task.Status) {
	now := map[string]task.Status{}
	var ids []string
	for _, c := range p.step.Changes {
		if s, ok := to[c.ID]; ok {
			t := p.tree.Tasks[c.ID]
			now[c.ID], t.Status = t.Status, s
			ids = append(ids, c.ID)
		}
	}
	slices.SortStableFunc(ids, func(x, y string) int { return p.tree.Depth(y) - p.tree.Depth(x) })

	var under []string // may be behind the parents above them now
	for _, id := range ids {
		t := p.tree.Tasks[id]
		if slices.ContainsFunc(p.tree.Descendants(id), func(d *task.Task) bool {
			return d.Status.Rank() < t.Status.Rank()
		}) {
			t.Status = now[id]
			p.leave(id, task.LeftOpen)
			continue
		}
		if t.Status.Rank() < now[id].Rank() {
			p.back = append(p.back, change{task: t, to: t.Status})
			under = append(under, id)
		} else {
			p.ahead = append(p.ahead, change{task: t, to: t.Status})
		}
	}
	for _, f := range p.fields {
		if f.to.parent != f.from.parent {
			under = append(under, f.id)
		}
	}
	p.pulled = pullBacks(p.tree, under, map[string]task.Status{})
	p.back = append(p.back, p.pulled...)
	shallowFirst(p.tree, p.back)
}

// write makes the planned writes, folds the board's repair into them and
// reports what landed.
func (p *revertPlan) write() (*task.Reverted, error) {
	a := p.a
	landed := map[string]bool{}
	err := p.writeFields(landed)
	if err == nil {
		var ids []string
		ids, err = a.writeAll(slices.Concat(p.back, p.ahead))
		for _, id := range ids {
			landed[id] = true
		}
	}

	out := p.report(landed)
	if len(landed) == 0 {
		return out, err
	}
	pulled := slices.DeleteFunc(p.pulled, func(c change) bool { return !landed[c.task.ID] })
	out.Pulled = plannedTasks(pulled)
	reloadErr := a.reloadAfterWrite()
	switch {
	case err != nil && reloadErr != nil:
		// Not an ErrReadBack, which would say that all of it landed.
		return out, fmt.Errorf("%w; %v", err, reloadErr)
	case err != nil:
		out.Pulled = a.reread(out.Pulled)
		return out, err
	case reloadErr != nil:
		return out, reloadErr
	}
	// A task may need an alias now; its status should already fit.
	_, err = a.healFolded()
	out.Pulled = a.reread(out.Pulled)
	return out, err
}

// writeFields writes the planned fields, noting each id it wrote to. A parent
// goes before the tasks beneath it: with the chain above in place, no move
// makes a loop on the way.
func (p *revertPlan) writeFields(landed map[string]bool) error {
	repo := p.a.repo
	fields := slices.Clone(p.fields)
	slices.SortStableFunc(fields, func(x, y *fieldWrite) int { return p.tree.Depth(x.id) - p.tree.Depth(y.id) })
	for _, f := range fields {
		if f.title != nil {
			if err := repo.SetTitle(f.id, *f.title); err != nil {
				return err
			}
			landed[f.id] = true
		}
		if f.description != nil {
			if err := repo.SetDescription(f.id, *f.description); err != nil {
				return err
			}
			landed[f.id] = true
		}
		if err := p.writeLabels(f, landed); err != nil {
			return err
		}
	}
	return nil
}

// writeLabels writes the labels of f, its place among them, as one operation.
func (p *revertPlan) writeLabels(f *fieldWrite, landed map[string]bool) error {
	f.swap(task.ParentPrefix, f.from.parent, f.to.parent)
	f.swap(task.CatPrefix, f.from.cat, f.to.cat)
	f.swap(task.OrdPrefix, f.from.ord, f.to.ord)
	if len(f.add) == 0 && len(f.remove) == 0 {
		return nil
	}
	write := func() error { return p.a.repo.SetLabels(f.id, f.add, f.remove) }
	var err error
	if f.to != f.from {
		err = p.a.place(f.id, write)
	} else {
		err = write()
	}
	if err != nil {
		return err
	}
	landed[f.id] = true
	return nil
}

// swap replaces the value of a reserved label, "" being none. A value that
// stays is not named: SetLabels would drop the add and keep the remove.
func (f *fieldWrite) swap(prefix, from, to string) {
	if from == to {
		return
	}
	if from != "" {
		f.remove = append(f.remove, prefix+from)
	}
	if to != "" {
		f.add = append(f.add, prefix+to)
	}
}

// report lists, in step order, what landed of the step and what was left.
func (p *revertPlan) report(landed map[string]bool) *task.Reverted {
	out := &task.Reverted{}
	var ids []string
	for _, c := range p.step.Changes {
		ids = append(ids, c.ID)
	}
	for _, id := range append(ids, p.step.Missing...) {
		if landed[id] {
			out.Written = append(out.Written, id)
		}
		if reason, ok := p.left[id]; ok {
			out.Left = append(out.Left, task.Left{ID: id, Reason: reason})
		}
	}
	return out
}
