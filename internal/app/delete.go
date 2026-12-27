package app

import (
	"errors"
	"fmt"
	"slices"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
)

// ErrPushed reports a delete of a task a remote already holds. Delete is for
// a task created by accident, before anyone else could see it; removing the
// local refs of a pushed one would not remove it anywhere else, and the next
// fetch would bring it back. The concrete error is a *PushedError.
var ErrPushed = errors.New("tasker: the task is already pushed")

// PushedError names the task that is already pushed.
type PushedError struct{ Task *task.Task }

func (e *PushedError) Error() string {
	return fmt.Sprintf("tasker: task %s is already pushed; cancel it instead", refOf(e.Task))
}

// Is lets errors.Is(err, ErrPushed) recognise a *PushedError.
func (e *PushedError) Is(target error) bool { return target == ErrPushed }

// deleteNeedsForce refuses a delete that would take subtasks with it. Unlike
// a close, it counts every subtask, open or not: all of them would go.
type deleteNeedsForce struct {
	t *task.Task
	n int
}

func (e *deleteNeedsForce) Error() string {
	if e.n == 1 {
		return fmt.Sprintf("tasker: task %s has 1 subtask; use --force to delete it too", refOf(e.t))
	}
	return fmt.Sprintf("tasker: task %s has %d subtasks; use --force to delete them with it", refOf(e.t), e.n)
}

func (e *deleteNeedsForce) Is(target error) bool { return target == ErrNeedsForce }

// refOf is how an error names a task: its alias, or its short id.
func refOf(t *task.Task) string {
	if t.Alias != "" {
		return t.Alias
	}
	return t.ID[:7]
}

// CheckDelete reports what Delete would refuse, without writing anything: a
// reference that names no task, subtasks with no force to take them, or a
// task — or any task beneath it — that a remote already holds.
func (a *App) CheckDelete(ref string, force bool) error {
	t, err := a.board.Resolve(ref)
	if err != nil {
		return err
	}
	_, err = a.checkDelete(t, force)
	return err
}

// checkDelete is CheckDelete on a resolved task. It returns the tasks a
// delete removes, in the order they are removed: deepest first, the named
// task last, so a failure part way never leaves a subtask without its parent.
func (a *App) checkDelete(t *task.Task, force bool) ([]*task.Task, error) {
	desc := a.board.Descendants(t.ID)
	if len(desc) > 0 && !force {
		return nil, &deleteNeedsForce{t: t, n: len(desc)}
	}
	order := append(slices.Clone(desc), t)
	slices.Reverse(order[:len(desc)])
	for _, d := range order {
		pushed, err := a.repo.Pushed(d.ID)
		if err != nil {
			return nil, err
		}
		if pushed {
			return nil, &PushedError{Task: d}
		}
	}
	return order, nil
}

// Delete removes a task created by accident from this clone — for real, not
// as a status — together with its subtasks when force is given. It returns
// the removed tasks as they were, the named one last. The parent the task
// leaves keeps its status.
func (a *App) Delete(ref string, force bool) ([]*task.Task, error) {
	if _, err := a.Heal(); err != nil {
		return nil, err
	}
	t, err := a.board.Resolve(ref)
	if err != nil {
		return nil, err
	}
	order, err := a.checkDelete(t, force)
	if err != nil {
		return nil, err
	}

	var removed []*task.Task
	var removeErr error
	for _, d := range order {
		if err := a.removeTask(d.ID); err != nil {
			removeErr = err
			break
		}
		removed = append(removed, d)
	}
	if err := a.reloadAfterWrite(); err != nil {
		return removed, errors.Join(removeErr, err)
	}
	if removeErr != nil {
		return removed, removeErr
	}
	return removed, nil
}

// removeTask removes one task from the repository, through the hook a test
// set with SetRemoveForTest when there is one.
func (a *App) removeTask(id string) error { return a.removeWith(id, a.repo.Remove) }

// removeAt is removeTask for one that must still have the head r names.
func (a *App) removeAt(r gitbug.Removal) error {
	return a.removeWith(r.ID, func(id string) error { return a.repo.RemoveAt(id, r.Head) })
}

func (a *App) removeWith(id string, remove func(string) error) error {
	if a.remove != nil {
		return a.remove(id, remove)
	}
	return remove(id)
}
