package app

import (
	"errors"
	"fmt"

	"github.com/greendwin/tasker/internal/task"
)

// ErrNeedsForce is the errors.Is target for the refusal to close a task that
// still has open work beneath it; the concrete error is a *NeedsForceError,
// which names that work.
var ErrNeedsForce = errors.New("tasker: the task has open subtasks")

// NeedsForceError reports that done or cancel would have taken open subtasks
// with it. Closing a parent closes everything under it, which is almost never
// what a slip of the keyboard meant, so it is asked for twice.
type NeedsForceError struct {
	// Task is the task the command named.
	Task *task.Task
	// Open is every open descendant of it, in the order a tree draws them.
	Open []*task.Task
}

func (e *NeedsForceError) Error() string {
	return fmt.Sprintf("tasker: task %s has %d open subtasks; use --force", e.Task.ID, len(e.Open))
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

// CheckStatus reports what SetStatus would refuse, without writing anything: a
// reference that names no task, or open subtasks with no force to carry them.
//
// It exists because the commands take several references at once and a refusal
// has to leave the whole run unwritten. Checking each reference up front is the
// only way to promise that; checking as it goes would let the first reference
// be written and the second refuse.
func (a *App) CheckStatus(ref string, s task.Status, force bool) error {
	t, err := a.board.Resolve(ref)
	if err != nil {
		return err
	}
	_, err = a.plan(t, s, force)
	return err
}

// SetStatus moves a task to a status, together with everything that follows
// from it: the descendants a close carries with it, and the ancestors the
// change closes or reopens.
//
// It returns the tasks it changed, read off the board as it stands afterwards,
// with the named task first and the rest in the order they were written. A task
// already in the asked-for status is not a change: nothing is written and
// nothing is returned. Writing is not atomic — a failure part way through
// leaves the writes already made, and those tasks are returned alongside the
// error so the caller can report what did happen.
func (a *App) SetStatus(ref string, s task.Status, force bool) ([]*task.Task, error) {
	if _, err := a.Heal(); err != nil {
		return nil, err
	}

	t, err := a.board.Resolve(ref)
	if err != nil {
		return nil, err
	}
	changes, err := a.plan(t, s, force)
	if err != nil || len(changes) == 0 {
		return nil, err
	}

	var written []string
	var writeErr error
	for _, c := range changes {
		if err := a.write(c); err != nil {
			writeErr = err
			break
		}
		written = append(written, c.task.ID)
	}

	if err := a.Reload(); err != nil {
		if writeErr != nil {
			return nil, writeErr
		}
		return nil, err
	}
	return a.namedFirst(t.ID, written), writeErr
}

// plan is every change one transition makes, in the order they are to be
// written: the open descendants a close carries with it, then the named task,
// then the ancestors that follow from it. A forced reset to pending also
// resets every descendant that is not pending, after the named task, and
// does so even when the named task is pending already.
func (a *App) plan(t *task.Task, s task.Status, force bool) ([]change, error) {
	if s == task.StatusPending && force {
		var out []change
		if t.Status != s {
			out = append(out, change{task: t, to: s})
			out = append(out, a.cascade(t, s, out)...)
		}
		for _, d := range a.board.Descendants(t.ID) {
			if d.Status != task.StatusPending {
				out = append(out, change{task: d, to: s})
			}
		}
		return out, nil
	}
	if s == task.StatusInReview && len(a.board.Children[t.ID]) > 0 {
		return nil, &ReviewParentError{Task: t}
	}
	if t.Status == s {
		return nil, nil
	}

	var out []change
	if s.Closed() {
		// Closing a task closes the work beneath it, so the descendants are
		// written first: if the run fails part way, what is left is a task
		// still open over finished children, not a closed task hiding open
		// ones.
		open := openDescendants(a.board, t)
		if len(open) > 0 && !force {
			return nil, &NeedsForceError{Task: t, Open: open}
		}
		for _, d := range open {
			out = append(out, change{task: d, to: s})
		}
	}
	out = append(out, change{task: t, to: s})

	return append(out, a.cascade(t, s, out)...), nil
}

// ReviewParentError refuses review on a task with subtasks: only a task
// without subtasks goes to review, and a parent's status follows its
// children — in progress while work is open beneath it, done once all of it
// is finished.
type ReviewParentError struct {
	Task *task.Task
}

func (e *ReviewParentError) Error() string {
	return fmt.Sprintf("tasker: %s has subtasks; only a task without subtasks goes to review", refOf(e.Task))
}

// cascade is what the ancestors do about a change: close as the last open work
// beneath them finishes, or come back to in-progress as work resumes under
// them. Both walk nearest-first and stop at the first ancestor that does not
// qualify, and neither is asked for — a parent's state is a statement about its
// children, so it follows them.
func (a *App) cascade(t *task.Task, s task.Status, planned []change) []change {
	// The ancestors are judged against the board as it will be once planned is
	// written, not as it is now: the named task is already done by the time its
	// parent is asked whether all of its children are.
	after, status := statusAfter(planned)

	var out []change
	for _, anc := range a.board.Ancestors(t.ID) {
		var to task.Status
		switch {
		case s.Closed():
			// Auto-close upward: an open ancestor whose children are all
			// accounted for — done or cancelled — is finished itself.
			if status(anc).Closed() || !allChildrenClosed(a.board, anc, status) {
				return out
			}
			to = task.StatusDone
		default:
			// Reopen upward: a closed ancestor over work that has resumed is
			// in progress again. The spec asks for the chain to come back "as
			// far up as it was auto-closed", but a snapshot does not record
			// why an ancestor was closed, so the stop condition is the first
			// ancestor that is already open — the nearest point from which the
			// chain above it was not closed by this child.
			if !status(anc).Closed() {
				return out
			}
			to = task.StatusInProgress
		}
		after[anc.ID] = to
		out = append(out, change{task: anc, to: to})
	}
	return out
}

// applyChanges writes each change in order and reloads the board, also after
// a failed write, so the board shows whatever landed. An empty plan writes and
// reloads nothing.
func (a *App) applyChanges(changes []change) error {
	if len(changes) == 0 {
		return nil
	}
	var writeErr error
	for _, c := range changes {
		if writeErr = a.write(c); writeErr != nil {
			break
		}
	}
	if err := a.Reload(); writeErr == nil {
		return err
	}
	return writeErr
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
	closed, label := task.StatusLabel(c.to)

	var add []string
	if label != "" {
		add = []string{task.StatusPrefix + label}
	}
	if err := a.repo.SetLabels(c.task.ID, add, statusLabelsExcept(label)); err != nil {
		return err
	}
	return a.repo.SetClosed(c.task.ID, closed)
}

// namedFirst reads the written ids off the reloaded board, with the named task
// first — it is the one the command was about — and the rest in write order.
func (a *App) namedFirst(named string, written []string) []*task.Task {
	out := make([]*task.Task, 0, len(written))
	for _, id := range written {
		if id == named {
			out = append(out, a.board.Tasks[id])
		}
	}
	for _, id := range written {
		if id != named {
			out = append(out, a.board.Tasks[id])
		}
	}
	return out
}

// openDescendants is every task beneath t that is not closed, in the order a
// tree draws them.
func openDescendants(b *task.Board, t *task.Task) []*task.Task {
	var out []*task.Task
	for _, d := range b.Descendants(t.ID) {
		if !d.Status.Closed() {
			out = append(out, d)
		}
	}
	return out
}

// allChildrenClosed reports whether every child of t is done or cancelled,
// judged by the given status function rather than the board, so that changes
// about to be written count. A task with no children at all is not held open by
// one.
func allChildrenClosed(b *task.Board, t *task.Task, status func(*task.Task) task.Status) bool {
	for _, c := range b.Children[t.ID] {
		if !status(c).Closed() {
			return false
		}
	}
	return true
}

// statusLabelsExcept is every t:status: label tasker writes apart from keep,
// which is the removal list a transition hands to SetLabels. Deriving it from
// the statuses rather than spelling the values out again keeps it in step with
// task.StatusLabel.
func statusLabelsExcept(keep string) []string {
	all := []task.Status{
		task.StatusPending, task.StatusInProgress, task.StatusInReview,
		task.StatusDone, task.StatusCancelled,
	}

	var out []string
	for _, s := range all {
		if _, label := task.StatusLabel(s); label != "" && label != keep {
			out = append(out, task.StatusPrefix+label)
		}
	}
	return out
}
