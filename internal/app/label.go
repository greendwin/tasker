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
// task's labels changed. Adding a label the task has, or removing one it lacks,
// is not a change: nothing is written and false is returned. The reserved t:
// labels are never touched. The board is reloaded after a write, like Edit.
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
		return false, err
	}
	after, ok := a.board.Tasks[id]
	if !ok {
		return false, errors.New("tasker: the task " + id + " is no longer in the repository it was written to")
	}
	return !slices.Equal(before, after.Labels), nil
}
