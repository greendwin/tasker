package app

import (
	"errors"
	"fmt"
	"slices"

	"github.com/greendwin/tasker/internal/task"
)

// CheckLabels is the validation SetLabels starts with, on its own: every added
// label must pass task.ValidateLabel, a removed one only has to be named and
// not reserved (git-bug takes labels tasker would refuse, such as an imported
// "good first issue", and they must stay removable), and none may be both
// added and removed. A run
// over several tasks calls it first, so a bad label refuses the whole run
// before any task is written.
func (a *App) CheckLabels(add, remove []string) error {
	for _, l := range add {
		if err := task.ValidateLabel(l); err != nil {
			return err
		}
		if l == task.TodoScope(task.TodoAll) {
			return fmt.Errorf("%w: %q is reserved: the scope \"all\" means every scope", task.ErrBadLabel, l)
		}
	}
	for _, l := range remove {
		if l == "" || task.IsReserved(l) {
			return task.ValidateLabel(l)
		}
	}
	for _, l := range add {
		if slices.Contains(remove, l) {
			return fmt.Errorf("%w: label %q is both added and removed", task.ErrBadLabel, l)
		}
	}
	return nil
}

// SetLabels adds and removes user labels on one task and reports whether the
// task's labels changed (on a failed read-back, whether the write changed
// them, worked out from what was asked). Adding a label the task has, or
// removing one it lacks, is not a change: nothing is written and false is
// returned. The reserved t: labels are never touched. The board is reloaded
// after a write, like Edit.
func (a *App) SetLabels(ref string, add, remove []string) (bool, error) {
	if err := a.CheckLabels(add, remove); err != nil {
		return false, err
	}
	if _, err := a.Heal(); err != nil {
		return false, err
	}
	t, err := a.board.Resolve(ref)
	if err != nil {
		return false, err
	}
	id, before := t.ID, slices.Clone(t.Labels)

	if err := a.repo.SetLabels(id, add, remove); err != nil {
		return false, err
	}
	if err := a.reloadAfterWrite(); err != nil {
		// The write landed; the stale board cannot say what it changed, so
		// say it from what was asked.
		return labelsChange(before, add, remove), err
	}
	after, ok := a.board.Tasks[id]
	if !ok {
		return false, errors.New("tasker: the task " + id + " is no longer in the repository it was written to")
	}
	return !slices.Equal(before, after.Labels), nil
}

// labelsChange reports whether adding add and removing remove changes labels:
// an added label it lacks, or a removed one it has.
func labelsChange(labels, add, remove []string) bool {
	for _, l := range add {
		if !slices.Contains(labels, l) {
			return true
		}
	}
	for _, l := range remove {
		if slices.Contains(labels, l) {
			return true
		}
	}
	return false
}
