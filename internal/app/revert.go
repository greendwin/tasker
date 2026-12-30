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
// What the step created is removed, or closed when it cannot be: see
// planCreated. One that someone has worked on since is left alone, and the
// whole step with it. A new task with open subtasks is cancelled together
// with them, but only if there are no more than over; otherwise the error is
// ErrNeedsForce and a *task.OpenSubtasksError, and nothing of the step was
// written. What the step removed is brought back.
func (a *App) Revert(step task.Step, over int) (*task.Reverted, error) {
	// Another process may have written since the last load, and its writes
	// must read as changed since.
	if err := a.reloadIfMoved(); err != nil {
		return &task.Reverted{}, err
	}
	if _, err := a.Heal(); err != nil {
		return &task.Reverted{}, err
	}
	did, err := a.repo.ReadStep(step.Commits)
	if err != nil {
		return &task.Reverted{}, err
	}
	p, err := a.planRevert(did, over)
	if err != nil {
		return &task.Reverted{}, err
	}
	return p.write()
}

// revertPlan is what a revert will write, and what it leaves alone.
type revertPlan struct {
	a    *App
	step gitbug.Step
	// tree is the tasks as the revert leaves them; only the parents, the
	// children, the categories, the statuses and the aliases are kept up.
	tree   *task.Board
	fields []*fieldWrite
	back   []change // the step's statuses to lower
	ahead  []change // the step's statuses to raise, deepest first
	pulled []change // the parents to pull back, nearest first

	restored []*restoreWrite // what the step removed, a parent before its subtasks
	reopened []string        // the categories the step closed
	closed   []string        // the categories to close
	removed  []gitbug.Removal
	// frees come first, for a restored task to take the alias, and gives
	// last, when the removed task that held it is gone.
	frees, gives []aliasWrite
	// cats are the categories that restored and reopened put on the board.
	cats map[string]bool
	// forced are the tasks to cancel that the step has nothing on.
	forced []string
	// instead is what is done to a new task in place of removing it.
	instead reasons
	// settled are the new ones that were cancelled or closed before.
	settled map[string]bool

	// categories are the ids of the step that are categories, not tasks.
	categories map[string]bool

	// left is why a field or the place of an id was left alone, leftStatus why
	// its status was: a pull-back settles the latter.
	left, leftStatus reasons

	// stored is the status each task has on the board as far as the revert
	// knows; a status is written only over that one.
	stored map[string]task.Status

	tried              bool            // a write was made, landed or not
	landed, pulledBack map[string]bool // ids written to as planned, and pulled back
}

// reasons is why each id was left alone.
type reasons map[string]string

// leave notes why id is left alone; the first reason stays.
func (r reasons) leave(id, reason string) {
	if _, ok := r[id]; !ok {
		r[id] = reason
	}
}

// fieldWrite is what to put back on one task or category, all but the status.
type fieldWrite struct {
	id                 string
	title, description *string
	add, remove        []string // labels, the place's and the alias's too
	dropAlias          string   // the alias to take off, with none to replace it
	from, to           place
	now                task.Snapshot // what it was planned on
}

// place is where a task stands; for a category only ord is set.
type place struct{ parent, cat, ord string }

func newRevertPlan(a *App, step gitbug.Step) *revertPlan {
	categories := map[string]bool{}
	for _, c := range step.Changes {
		categories[c.ID] = c.After.Category
	}
	return &revertPlan{
		a: a, step: step, cats: map[string]bool{}, categories: categories,
		left: reasons{}, leftStatus: reasons{}, instead: reasons{},
		settled: map[string]bool{}, stored: map[string]task.Status{},
		landed: map[string]bool{}, pulledBack: map[string]bool{},
	}
}

// planRevert plans every write against the healed board.
func (a *App) planRevert(step gitbug.Step, over int) (*revertPlan, error) {
	p := newRevertPlan(a, step)
	p.tree = &task.Board{Tasks: make(map[string]*task.Task, len(a.board.Tasks))}
	for id, t := range a.board.Tasks {
		c := *t
		p.tree.Tasks[id] = &c
	}
	snaps := make(map[string]task.Snapshot, len(a.snaps))
	for _, s := range a.snaps {
		snaps[s.ID] = s
		p.stored[s.ID] = storedStatus(s)
	}

	// What comes back goes first: the rest may be put under it.
	for _, c := range step.Changes {
		if s := snaps[c.ID]; !c.Created && s.Closed && !c.Before.Status.Closed() && c.After.Status.Closed() && isCategory(s) {
			p.planReopen(c, s)
		}
	}
	if err := p.planRestores(); err != nil {
		return nil, err
	}

	statuses := map[string]task.Status{}
	var closing []string
	for _, c := range step.Changes {
		if c.Created {
			continue
		}
		s := snaps[c.ID]
		t, cat := p.tree.Tasks[c.ID], a.board.CategoryByID[c.ID]
		if s.ID == "" || t == nil && cat == nil && !p.cats[c.ID] { // gone, a closed category included
			if !(isCategory(s) && c.Before.Status.Closed()) { // it is closed again
				p.left.leave(c.ID, task.LeftChanged)
			}
			continue
		}
		p.planFields(c, s)
		if cat != nil && c.Before.Status.Closed() && !c.After.Status.Closed() {
			closing = append(closing, c.ID)
		}
		if t != nil && restores(p.leftStatus, c.ID, c.Before.Status, c.After.Status, t.Status) {
			statuses[c.ID] = c.Before.Status
		}
	}
	for _, id := range step.Missing {
		if slices.Contains(step.Created, id) {
			return p.alone(id, task.LeftChanged), nil
		}
		p.left.leave(id, task.LeftChanged)
	}

	p.dropLoops()
	p.tree.Children = map[string][]*task.Task{}
	for _, t := range p.tree.Tasks {
		if t.ParentID != "" {
			p.tree.Children[t.ParentID] = append(p.tree.Children[t.ParentID], t)
		}
	}
	if id, reason, err := p.planCreated(over); err != nil {
		return nil, err
	} else if reason != "" {
		return p.alone(id, reason), nil
	}
	for _, id := range closing {
		if p.hasStories(id) {
			p.left.leave(id, task.LeftStories)
		} else {
			p.closed = append(p.closed, id)
		}
	}
	p.planAliases(p.planStatuses(statuses))
	return p, nil
}

// restores tells whether one field of id is to be put back: the step changed
// it, and it still reads as the step left it. One that reads neither so nor
// as before was changed since, which it notes in left.
func restores[T comparable](left reasons, id string, before, after, now T) bool {
	if before == after || now == before {
		return false
	}
	if now != after {
		left.leave(id, task.LeftChanged)
		return false
	}
	return true
}

// planFields plans all but the status of the task or category c changed, s
// being how it is stored now.
func (p *revertPlan) planFields(c task.TaskChange, s task.Snapshot) {
	now := task.ParseLabels(s.Labels)
	f := &fieldWrite{id: c.ID, now: s, from: place{now.Parent, now.Cat, now.Ord}}
	f.to = f.from

	if restores(p.left, c.ID, c.Before.Title, c.After.Title, s.Title) {
		if cat := p.a.board.CategoryByID[c.ID]; cat != nil && p.a.liveCategoryNamed(c.Before.Title, cat) != nil {
			p.left.leave(c.ID, task.LeftNameTaken)
		} else {
			f.title = &c.Before.Title
		}
	}
	if restores(p.left, c.ID, c.Before.Description, c.After.Description, s.Description) {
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
	p.planImages(f, c)

	p.planPlace(f, c)
	p.fields = append(p.fields, f)
}

// planImages plans the way back to the images c found. They are judged
// together, on the numbers c changed: an image attached since has another one.
func (p *revertPlan) planImages(f *fieldWrite, c task.TaskChange) {
	numbers := map[int]bool{}
	for _, l := range slices.Concat(c.ImagesAdded, c.ImagesRemoved) {
		if im, ok := task.ParseImage(l); ok {
			numbers[im.Number] = true
		}
	}
	now := storedImages(f.now, func(im task.Image) bool { return numbers[im.Number] })
	switch {
	case slices.Equal(now, c.ImagesRemoved): // as before, or c changed none
	case slices.Equal(now, c.ImagesAdded):
		f.add = append(f.add, c.ImagesRemoved...)
		f.remove = append(f.remove, c.ImagesAdded...)
	default:
		p.left.leave(c.ID, task.LeftChanged)
	}
}

// storedImages is the image records in s that keep wants, as TaskChange has
// them: raw and sorted, without those that cannot be read.
func storedImages(s task.Snapshot, keep func(task.Image) bool) []string {
	var labels []string
	for _, l := range s.Labels {
		if im, ok := task.ParseImage(l); ok && keep(im) {
			labels = append(labels, l)
		}
	}
	slices.Sort(labels)
	return labels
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
	if !restores(p.left, c.ID, b, a, now) {
		return
	}
	if reason := p.goneFrom(before); moved && reason != "" {
		p.left.leave(c.ID, reason)
		return
	}
	f.to = before
	if before.ord == "" {
		f.to.ord = f.from.ord // a key is never missing for long
	}
	if t := p.tree.Tasks[c.ID]; t != nil {
		t.ParentID, t.CatID = before.parent, before.cat
	}
}

// goneFrom is why nothing can be put at to any more: its parent, or its
// category, is off the board or cannot be read. "" when both are there.
func (p *revertPlan) goneFrom(to place) string {
	id := to.parent
	if id == "" {
		id = to.cat
	}
	if id == "" || p.a.board.CategoryByID[id] != nil || p.cats[id] {
		return ""
	}
	t := p.tree.Tasks[id]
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
			t := p.tree.Tasks[f.id]
			t.ParentID, t.CatID = f.from.parent, f.from.cat
			p.left.leave(f.id, task.LeftChanged)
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
// is left alone, and the tasks above must see it as it stays. It returns the
// statuses of the parents pulled back, which the tree does not show.
func (p *revertPlan) planStatuses(to map[string]task.Status) map[string]task.Status {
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
			p.leftStatus.leave(id, task.LeftOpen)
			continue
		}
		if t.Status.Rank() < now[id].Rank() {
			p.back = append(p.back, change{task: t, to: t.Status})
			under = append(under, id)
		} else {
			p.ahead = append(p.ahead, change{task: t, to: t.Status})
		}
	}
	// The tasks to cancel are among them; all go deepest first.
	slices.SortStableFunc(p.ahead, func(x, y change) int { return p.tree.Depth(y.task.ID) - p.tree.Depth(x.task.ID) })
	for _, w := range p.restored {
		under = append(under, w.id)
	}
	for _, f := range p.fields {
		if f.to.parent != f.from.parent {
			under = append(under, f.id)
		}
	}
	pulled := map[string]task.Status{}
	p.pulled = pullBacks(p.tree, under, pulled)
	return pulled
}

// write makes the planned writes, folds the board's repair into them and
// reports what landed.
func (p *revertPlan) write() (*task.Reverted, error) {
	a := p.a
	err := p.writeAll()
	out := p.report()
	if !p.tried {
		return out, err
	}
	pulled := slices.DeleteFunc(p.pulled, func(c change) bool { return !p.pulledBack[c.task.ID] })
	out.Pulled = plannedTasks(pulled)
	// Also after a first write that failed: it may have landed in part.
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

// writeAll makes the planned writes, stopping at the first failure.
//
// Restores, fields, moves and lowered statuses go in one run, a parent before
// the tasks beneath it: when a task is moved or brought back, all above its
// new place is in place and lowered, so no move makes a loop or puts open work
// under a closed parent on the way. The raised statuses follow, deepest first.
// A failure up to there leaves no parent or status for a heal, whose commit
// would not be the revert's; only an open task that came back without an alias
// gets one from it. What goes off the board goes last; when a removal fails, the
// heal lowers what was raised over that task, and a second try raises it.
func (p *revertPlan) writeAll() error {
	type write struct {
		id string
		do func() error
	}
	for _, w := range p.frees {
		if err := p.writeAlias(w); err != nil {
			return err
		}
	}
	var writes []write
	for _, w := range p.restored {
		writes = append(writes, write{w.id, func() error { return p.writeRestore(w) }})
	}
	for _, id := range p.reopened {
		writes = append(writes, write{id, func() error { return p.writeClosed(id, false) }})
	}
	for _, f := range p.fields {
		writes = append(writes, write{f.id, func() error { return p.writeFields(f) }})
	}
	for _, c := range p.back {
		writes = append(writes, write{c.task.ID, func() error { return p.writeStatus(c, p.landed) }})
	}
	for _, c := range p.pulled {
		writes = append(writes, write{c.task.ID, func() error { return p.writeStatus(c, p.pulledBack) }})
	}
	slices.SortStableFunc(writes, func(x, y write) int { return p.tree.Depth(x.id) - p.tree.Depth(y.id) })
	for _, w := range writes {
		if err := w.do(); err != nil {
			return err
		}
	}
	for _, c := range p.ahead {
		if err := p.writeStatus(c, p.landed); err != nil {
			return err
		}
	}
	// An alias goes only once its task is closed: an open one needs it.
	for _, f := range p.fields {
		if f.dropAlias == "" {
			continue
		}
		if err := p.writeAlias(aliasWrite{id: f.id, from: f.dropAlias}); err != nil {
			return err
		}
	}
	for _, id := range p.closed {
		if err := p.writeClosed(id, true); err != nil {
			return err
		}
	}
	for _, r := range p.removed {
		if err := p.try(r.ID, p.landed, func() error { return p.a.removeAt(r) }); err != nil {
			return err
		}
	}
	for _, w := range p.gives {
		if err := p.writeAlias(w); err != nil {
			return err
		}
	}
	return nil
}

// try runs one write to id and notes in landed that it did.
func (p *revertPlan) try(id string, landed map[string]bool, write func() error) error {
	p.tried = true
	if err := write(); err != nil {
		return err
	}
	landed[id] = true
	return nil
}

func (p *revertPlan) writeStatus(c change, landed map[string]bool) error {
	id := c.task.ID
	return p.try(id, landed, func() error {
		if err := p.a.writeFrom(c, p.stored[id]); err != nil {
			return err
		}
		p.stored[id] = c.to
		return nil
	})
}

// writeFields writes the planned fields of one task or category, its place
// among them, as one commit, unless another has written one of them since.
func (p *revertPlan) writeFields(f *fieldWrite) error {
	swap(&f.add, &f.remove, task.ParentPrefix, f.from.parent, f.to.parent)
	swap(&f.add, &f.remove, task.CatPrefix, f.from.cat, f.to.cat)
	swap(&f.add, &f.remove, task.OrdPrefix, f.from.ord, f.to.ord)
	if f.title == nil && f.description == nil && len(f.add)+len(f.remove) == 0 {
		return nil
	}
	edit := gitbug.Edit{Title: f.title, Description: f.description, Add: f.add, Remove: f.remove}
	write := func() error { return p.a.repo.EditIf(f.id, edit, f.stillAsPlanned) }
	return p.try(f.id, p.landed, func() error {
		if f.to != f.from {
			return p.a.place(f.id, write)
		}
		return write()
	})
}

// stillAsPlanned reports whether each field that f writes is in now as it was
// when f was planned.
func (f *fieldWrite) stillAsPlanned(now task.Snapshot) bool {
	m := task.ParseLabels(now.Labels)
	return (f.title == nil || now.Title == f.now.Title) &&
		(f.description == nil || now.Description == f.now.Description) &&
		(f.to == f.from || place{m.Parent, m.Cat, m.Ord} == f.from) &&
		!slices.ContainsFunc(f.add, func(l string) bool { return slices.Contains(now.Labels, l) }) &&
		!slices.ContainsFunc(f.remove, func(l string) bool { return !slices.Contains(now.Labels, l) })
}

// swap adds to add and remove what replaces the value of a reserved label, ""
// being none. A value that stays is not named: SetLabels would drop the add
// and keep the remove.
func swap(add, remove *[]string, prefix, from, to string) {
	if from == to {
		return
	}
	if from != "" {
		*remove = append(*remove, prefix+from)
	}
	if to != "" {
		*add = append(*add, prefix+to)
	}
}

// report lists, in step order, what landed of the step and what was left. A
// status left alone but pulled back is not: Pulled has it.
func (p *revertPlan) report() *task.Reverted {
	out := &task.Reverted{}
	var ids []string
	for _, c := range p.step.Changes {
		ids = append(ids, c.ID)
	}
	ids = append(ids, p.step.Missing...)
	for _, r := range p.step.Removed {
		if !slices.Contains(ids, r.ID) { // it has changes when it is back
			ids = append(ids, r.ID)
		}
	}
	for _, id := range append(ids, p.forced...) {
		if p.landed[id] {
			out.Written = append(out.Written, id)
		}
		if out.Instead == "" && (p.landed[id] || p.settled[id]) {
			out.Instead = p.instead[id]
		}
		reason, ok := p.left[id]
		if !ok && !p.pulledBack[id] {
			reason, ok = p.leftStatus[id]
		}
		if ok {
			out.Left = append(out.Left, task.Left{ID: id, Reason: reason, Category: p.categories[id]})
		}
	}
	return out
}
