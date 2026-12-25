package app

import (
	"errors"
	"fmt"
	"slices"

	"github.com/greendwin/tasker/internal/task"
)

// ErrNeedsForce is the errors.Is target for the refusal to move a task ahead
// of work still beneath it; the concrete error is a *NeedsForceError, which
// names that work.
var ErrNeedsForce = errors.New("tasker: the task has unfinished subtasks")

// NeedsForceError reports that done, cancel or review would have left a task
// further along than the work beneath it. Carrying that work along is almost
// never what a slip of the keyboard meant, so it is asked for twice.
type NeedsForceError struct {
	// Task is the task the command named.
	Task *task.Task
	// Open is every descendant of it that would be behind it, in the order a
	// tree draws them: for a close, those not yet closed; for review, those
	// still open.
	Open []*task.Task
	// To is the status the command was moving the task to.
	To task.Status
}

func (e *NeedsForceError) Error() string {
	noun := "unfinished"
	if e.To == task.StatusInReview {
		noun = "open"
	}
	return fmt.Sprintf("tasker: task %s has %d %s subtasks; use --force", e.Task.ID, len(e.Open), noun)
}

// Is lets errors.Is(err, ErrNeedsForce) recognise a *NeedsForceError.
func (e *NeedsForceError) Is(target error) bool {
	return target == ErrNeedsForce
}

// change is one write a status transition will make: the task, and the status
// it is to end up in.
type change struct {
	task *task.Task
	to   task.Status
}

// CheckStatuses reports what SetStatuses would refuse, writing nothing: a
// reference that names no task, or a named task that would end up ahead of
// work beneath it with no force to carry that work along.
//
// A refusal has to leave the whole command unwritten, so a caller that wants
// to say no before doing anything else asks here first. SetStatuses makes the
// same check itself before its first write.
func (a *App) CheckStatuses(refs []string, s task.Status, force bool) error {
	_, err := a.planStatuses(refs, s, force)
	return err
}

// SetStatuses moves every named task to s as one command, together with what
// follows from it: the descendants --force carries along, and the ancestors a
// lowered task pulls back. The whole set is planned and judged against the
// board as the command will leave it, so the order of refs does not matter:
// `done P c` finishes c and its parent P together. A duplicate reference
// counts once.
//
// Nothing moves a parent ahead unless it is named or carried by --force under
// a named task: finishing the last subtask leaves its parent where it is.
// There are two exceptions. start also starts every pending ancestor of what
// it starts, so no work in progress sits under a pending task. And review,
// done and cancel return to review a parent that was in review or closed
// before it went back to in-progress, once nothing beneath it is open; it is
// never closed for the user.
//
// It returns every task written, in write order, read off the board as it
// stands afterwards; a command with nothing to change writes nothing and
// returns nil, nil. Writing is not atomic, but the order keeps every state in
// between within the status rule, and a failure part way returns the tasks
// already written alongside the error, so the caller can report what did
// happen. When the board cannot be read back after the writes, those tasks
// are copies off the board as it was, at the status each write set.
func (a *App) SetStatuses(refs []string, s task.Status, force bool) ([]*task.Task, error) {
	if _, err := a.Heal(); err != nil {
		return nil, err
	}

	changes, err := a.planStatuses(refs, s, force)
	if err != nil || len(changes) == 0 {
		return nil, err
	}

	written, writeErr := a.writeAll(changes)
	if err := a.reloadAfterWrite(); err != nil {
		// The board cannot be read back: what was written is reported off
		// the board as it was, at the status each write set. A write error
		// is joined with it, so the caller still sees the board is stale.
		return plannedTasks(changes[:len(written)]), errors.Join(writeErr, err)
	}
	out := make([]*task.Task, 0, len(written))
	for _, id := range written {
		out = append(out, a.board.Tasks[id])
	}
	return out, writeErr
}

// planStatuses is every write one status command makes, in the order they are
// to be written, or the refusal that stops it before any write.
//
// The order of the steps is the decision: the targets (the named tasks and
// what --force carries), then the ancestors the lowered targets pull back, the
// pending ancestors start raises or the ones review and a close return to
// review, and only then the judge, so that it sees the board as the whole
// command leaves it — a descendant that is also a target counts at s.
func (a *App) planStatuses(refs []string, s task.Status, force bool) ([]change, error) {
	named, err := a.resolveAll(refs)
	if err != nil {
		return nil, err
	}

	targets := a.statusTargets(named, s, force)
	after, status := statusAfter(targets)

	var back, ahead []change
	var lowered []string
	for _, c := range targets {
		if s.Rank() < c.task.Status.Rank() {
			back = append(back, c)
			lowered = append(lowered, c.task.ID)
		} else {
			ahead = append(ahead, c)
		}
	}
	back = append(back, a.pullBacks(lowered, after)...)
	if s == task.StatusInProgress {
		ahead = append(ahead, a.raises(named, targets, after, status)...)
	}
	if s.Rank() > 0 {
		var finished []change // not done to cancelled, which finishes no work
		for _, c := range ahead {
			if c.task.Status.Rank() < s.Rank() {
				finished = append(finished, c)
			}
		}
		ahead = append(ahead, a.returns(finished, after, status)...)
	}

	if s.Rank() > 0 {
		for _, t := range named {
			var behind []*task.Task
			for _, d := range a.board.Descendants(t.ID) {
				if status(d).Rank() < s.Rank() {
					behind = append(behind, d)
				}
			}
			if len(behind) > 0 {
				return nil, &NeedsForceError{Task: t, Open: behind, To: s}
			}
		}
	}

	// Moves back go shallowest first and moves ahead deepest first: a parent
	// drops before the work beneath it does and rises only after it, so a
	// failure part way never leaves a task ahead of its work.
	a.shallowFirst(back)
	slices.SortStableFunc(ahead, func(x, y change) int {
		return a.board.Depth(y.task.ID) - a.board.Depth(x.task.ID)
	})
	return append(back, ahead...), nil
}

// raises is the changes start makes to the pending ancestors of its targets
// and of the named tasks (one already in progress is no target, yet a pending
// story above it is raised all the same): each becomes in-progress, so no work
// in progress sits under a pending task.
// It walks each PullChain, so it never reaches past a stub, and keeps walking
// past an open ancestor, since a pending story can sit above it. after is
// updated as it goes, so an ancestor two targets share is raised once and a
// named one is not raised at all.
func (a *App) raises(named []*task.Task, targets []change, after map[string]task.Status, status func(*task.Task) task.Status) []change {
	ids := make([]string, 0, len(named)+len(targets))
	for _, t := range named {
		ids = append(ids, t.ID)
	}
	for _, c := range targets {
		ids = append(ids, c.task.ID)
	}
	var out []change
	for _, id := range ids {
		for _, anc := range a.board.PullChain(id) {
			if status(anc) != task.StatusPending {
				continue
			}
			after[anc.ID] = task.StatusInProgress
			out = append(out, change{task: anc, to: task.StatusInProgress})
		}
	}
	return out
}

// returns is the changes that put back in review the ancestors of moved, the
// tasks a review or a close moves ahead: each one in progress whose previous
// status was in-review or closed, once nothing beneath it is open. Such a
// parent was pulled back by rework, and the rework is over. It goes to review
// even when it was closed before: closing it again is the user's to say.
//
// Each PullChain is walked nearest first, past the ancestors that are not
// open, and ends at the first open one that stays. after is updated as it
// goes, so a parent counts as in review for the one above it, and an ancestor
// two tasks share is returned once.
func (a *App) returns(moved []change, after map[string]task.Status, status func(*task.Task) task.Status) []change {
	open := func(t *task.Task) bool { return status(t).Rank() == 0 }
	var out []change
	for _, c := range moved {
		for _, anc := range a.board.PullChain(c.task.ID) {
			if !open(anc) {
				continue
			}
			if status(anc) != task.StatusInProgress || anc.PrevStatus.Rank() == 0 ||
				slices.ContainsFunc(a.board.Descendants(anc.ID), open) {
				break
			}
			after[anc.ID] = task.StatusInReview
			out = append(out, change{task: anc, to: task.StatusInReview})
		}
	}
	return out
}

// shallowFirst sorts cs in place by depth, shallowest first, keeping the
// order of changes at the same depth: the order every move back is written
// in, so that a parent drops before the work beneath it does.
func (a *App) shallowFirst(cs []change) {
	slices.SortStableFunc(cs, func(x, y change) int {
		return a.board.Depth(x.task.ID) - a.board.Depth(y.task.ID)
	})
}

// statusTargets is every task the command moves to s, in the order a tree
// draws them: each named task not already there, and what --force carries. A
// forced close carries every descendant not yet closed, a forced review every
// open descendant; descendants already at or past s are left alone. A forced
// reset to pending resets every descendant that is not pending, also when the
// named task is pending already.
func (a *App) statusTargets(named []*task.Task, s task.Status, force bool) []change {
	isTarget := make(map[string]bool)
	for _, t := range named {
		isTarget[t.ID] = t.Status != s
		if !force {
			continue
		}
		for _, d := range a.board.Descendants(t.ID) {
			if d.Status != s && (s == task.StatusPending || d.Status.Rank() < s.Rank()) {
				isTarget[d.ID] = true
			}
		}
	}

	var out []change
	visit := func(t *task.Task) {
		if isTarget[t.ID] {
			out = append(out, change{task: t, to: s})
		}
	}
	for _, r := range a.board.Roots {
		visit(r)
		for _, d := range a.board.Descendants(r.ID) {
			visit(d)
		}
	}
	return out
}

// pullBacks is the ancestor changes that bring each id's chain in line with
// its status: every ancestor ahead of the task drops to in-review when the
// task is in review, to in-progress when it is open, nearest first, stopping
// at the first ancestor not ahead of it — everything above that one already
// satisfies the rule against it. Pending and in-progress ancestors are never
// written.
//
// A task's status is after[id] when present, else the board's. after must not
// be nil: pullBacks records its own changes in it, so later ids and the
// caller see them. An ancestor two ids pull back is one change, at the status
// the later one left it.
func (a *App) pullBacks(ids []string, after map[string]task.Status) []change {
	var chains []pullChain
	for _, id := range ids {
		if t, ok := a.board.Tasks[id]; ok {
			chains = append(chains, pullChain{task: t, above: a.board.PullChain(id)})
		}
	}
	return pullAlong(chains, after)
}

// pullChain is one task and the ancestors, nearest first, that a pull-back
// judges it against: its own chain on the board, or the one it is about to
// join.
type pullChain struct {
	task  *task.Task
	above []*task.Task
}

// pullAlong is pullBacks over explicit chains.
func pullAlong(chains []pullChain, after map[string]task.Status) []change {
	status := func(t *task.Task) task.Status {
		if s, ok := after[t.ID]; ok {
			return s
		}
		return t.Status
	}

	var out []change
	at := make(map[string]int)
	for _, ch := range chains {
		rank := status(ch.task).Rank()
		to := task.StatusInProgress
		if rank == task.StatusInReview.Rank() {
			to = task.StatusInReview
		}
		for _, anc := range ch.above {
			if status(anc).Rank() <= rank {
				break
			}
			after[anc.ID] = to
			if i, ok := at[anc.ID]; ok {
				out[i].to = to
				continue
			}
			at[anc.ID] = len(out)
			out = append(out, change{task: anc, to: to})
		}
	}
	return out
}

// pullBackUnder is the pull-back a placement owes the chain it joins: the
// tasks under, which are about to become children of parentID, pull that parent
// and the chain above it back to what they are. It writes before the
// placement does, so no state in between has a task ahead of its work, and
// returns the ancestors it wrote, nearest first — after a failed write, only
// those that landed. A root placement, an empty parentID, writes nothing.
//
// The tasks are read off the reloaded board. When the board cannot be read
// back (ErrReadBack) they are copies off the board as it was, at the status
// each write set, as SetStatuses reports them. A caller that goes on to
// write re-reads them by id after its own final read-back.
//
// The pull-back is planned and written ahead of the reparent because a board
// reloaded after it already shows the ancestors healed in memory: nothing
// would be left to plan.
func (a *App) pullBackUnder(parentID string, under []*task.Task) ([]*task.Task, error) {
	parent := a.board.Tasks[parentID]
	if parent == nil {
		return nil, nil
	}
	chain := append([]*task.Task{parent}, a.board.PullChain(parentID)...)
	var chains []pullChain
	for _, t := range under {
		chains = append(chains, pullChain{task: t, above: chain})
	}
	planned := pullAlong(chains, map[string]task.Status{})
	if len(planned) == 0 {
		return nil, nil
	}

	ordered := slices.Clone(planned)
	a.shallowFirst(ordered)
	written, writeErr := a.writeAll(ordered)
	landed := make(map[string]bool, len(written))
	for _, id := range written {
		landed[id] = true
	}
	var landedChanges []change
	for _, c := range planned {
		if landed[c.task.ID] {
			landedChanges = append(landedChanges, c)
		}
	}

	if err := a.reloadAfterWrite(); err != nil {
		return plannedTasks(landedChanges), errors.Join(writeErr, err)
	}
	ids := make([]string, 0, len(landedChanges))
	for _, c := range landedChanges {
		ids = append(ids, c.task.ID)
	}
	return a.tasksByID(ids), writeErr
}

// tasksByID reads ids off the board as it stands now, skipping any gone.
func (a *App) tasksByID(ids []string) []*task.Task {
	out := make([]*task.Task, 0, len(ids))
	for _, id := range ids {
		if t, ok := a.board.Tasks[id]; ok {
			out = append(out, t)
		}
	}
	return out
}

// reread is ts read off the board as it stands now, by id: what a caller
// that reloaded after pullBackUnder reports instead of its copies.
func (a *App) reread(ts []*task.Task) []*task.Task {
	ids := make([]string, 0, len(ts))
	for _, t := range ts {
		ids = append(ids, t.ID)
	}
	return a.tasksByID(ids)
}

// writeAll writes each change in order, stopping at the first failure, and
// returns the ids it wrote. It does not reload the board.
func (a *App) writeAll(changes []change) ([]string, error) {
	var written []string
	for _, c := range changes {
		if err := a.write(c); err != nil {
			return written, err
		}
		written = append(written, c.task.ID)
	}
	return written, nil
}

// plannedTasks is each change's task as it was planned on, copied, with the
// status the change set.
func plannedTasks(cs []change) []*task.Task {
	out := make([]*task.Task, 0, len(cs))
	for _, c := range cs {
		t := *c.task
		t.Status = c.to
		out = append(out, &t)
	}
	return out
}

// statusAfter reads a task's status as it will be once planned is written.
// The map is the planned statuses by id; adding to it extends what the
// returned function reports.
func statusAfter(planned []change) (map[string]task.Status, func(*task.Task) task.Status) {
	after := make(map[string]task.Status, len(planned))
	for _, c := range planned {
		after[c.task.ID] = c.to
	}
	return after, func(x *task.Task) task.Status {
		if to, ok := after[x.ID]; ok {
			return to
		}
		return x.Status
	}
}

// write applies one planned change: the t:status: label first, then the
// entity's open/closed state.
//
// The label change removes every status label other than the one being set, not
// just the one the board derived. A task can carry a label its status does not
// reflect — a closed task reads as done whatever open-state label it kept — and
// leaving such a label behind would make the next transition read back wrong.
// Naming them all costs nothing: SetLabels drops the ones the task does not
// have, and writes nothing at all when that leaves no change.
//
// Labels go first so that a failure between the two writes leaves the task
// open: an open task with the right labels is visible and correctable, where a
// closed one with the wrong ones is neither.
func (a *App) write(c change) error {
	next := func() error {
		closed, label := task.StatusLabel(c.to)

		var add []string
		if label != "" {
			add = []string{task.StatusPrefix + label}
		}
		if err := a.repo.SetLabels(c.task.ID, add, task.StatusLabelsExcept(label)); err != nil {
			return err
		}
		return a.repo.SetClosed(c.task.ID, closed)
	}
	if a.writeHook != nil {
		return a.writeHook(c.task.ID, c.to, next)
	}
	return next()
}
