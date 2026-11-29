package app

import (
	"errors"

	"github.com/greendwin/tasker/internal/task"
)

var (
	// ErrNothingToEdit reports an edit that named no field to change. It is a
	// refusal rather than a silent success because a command that writes
	// nothing and reports a task updated is indistinguishable from one whose
	// flag was spelled wrong.
	ErrNothingToEdit = errors.New("tasker: nothing to edit: pass --title or --desc")
	// ErrNotRoot reports a category given to a task that is not a root story.
	// Categories group stories; a task is grouped by the story above it.
	ErrNotRoot = errors.New("tasker: only root stories have a category")
)

// Edit changes a task's title, its description, or both, and reports whether
// anything was written.
//
// An empty string leaves the field as it is, so the two can be set
// independently; an edit that leaves both alone is ErrNothingToEdit. A field
// given the text it already holds is not a change: nothing is written and false
// is returned, which is what lets the caller report the task as it is rather
// than claim an edit that never happened — the same promise SetStatus keeps by
// returning no tasks.
//
// The title is validated before either field is written, so a refused edit
// leaves the task exactly as it was. The two fields are separate writes, and a
// failure between them leaves the title written and the description not — the
// error says which field it was.
//
// The board is reloaded before Edit returns, so the caller reads the task back
// as it now is.
func (a *App) Edit(ref, title, description string) (bool, error) {
	if title == "" && description == "" {
		return false, ErrNothingToEdit
	}

	if title != "" {
		checked, err := checkTitle(title)
		if err != nil {
			return false, err
		}
		title = checked
	}
	description, err := checkDescription(description)
	if err != nil {
		return false, err
	}

	t, err := a.board.Resolve(ref)
	if err != nil {
		return false, err
	}

	changed := false
	if title != "" && title != t.Title {
		if err := a.repo.SetTitle(t.ID, title); err != nil {
			return false, err
		}
		changed = true
	}
	if description != "" && description != t.Description {
		if err := a.repo.SetDescription(t.ID, description); err != nil {
			return false, err
		}
		changed = true
	}
	if !changed {
		return false, nil
	}
	return true, a.Reload()
}

// SetCategory groups a root story under a category, or — with cat empty —
// ungroups it, and reports whether anything was written. A task that is not a
// root is ErrNotRoot: what groups it is the story above it, and a category of
// its own would never be read.
//
// The category a story already has is not a change: nothing is written and
// false is returned, so the caller does not report a move that never happened.
// It also cannot be written as one, since naming the same label as both the
// addition and the removal would take it off — SetLabels drops the redundant
// add and keeps the removal that has an effect.
//
// Otherwise the old category is taken off in the same write that puts the new
// one on, so a story is never under two headers at once, and the board is
// reloaded before SetCategory returns.
func (a *App) SetCategory(ref, cat string) (bool, error) {
	t, err := a.board.Resolve(ref)
	if err != nil {
		return false, err
	}
	// Where the category was given is judged before what it says, as Create
	// judges it: a category on something that is not a story is refused for
	// being there at all, and a better value would not make it belong.
	if t.ParentID != "" {
		return false, ErrNotRoot
	}

	cat, err = checkCategory(cat)
	if err != nil {
		return false, err
	}
	if t.Cat == cat {
		return false, nil
	}

	var add, remove []string
	if cat != "" {
		add = []string{task.CatPrefix + cat}
	}
	if t.Cat != "" {
		remove = []string{task.CatPrefix + t.Cat}
	}
	if err := a.repo.SetLabels(t.ID, add, remove); err != nil {
		return false, err
	}
	return true, a.Reload()
}
