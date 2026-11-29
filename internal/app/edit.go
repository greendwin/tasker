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

// Edit changes a task's title, its description, or both.
//
// An empty string leaves the field as it is, so the two can be set
// independently; an edit that leaves both alone is ErrNothingToEdit. The title
// is validated before either field is written, so a refused edit leaves the
// task exactly as it was. The two fields are separate writes, and a failure
// between them leaves the title written and the description not — the error
// says which field it was.
//
// The board is reloaded before Edit returns, so the caller reads the task back
// as it now is.
func (a *App) Edit(ref, title, description string) error {
	if title == "" && description == "" {
		return ErrNothingToEdit
	}

	if title != "" {
		checked, err := checkTitle(title)
		if err != nil {
			return err
		}
		title = checked
	}

	t, err := a.board.Resolve(ref)
	if err != nil {
		return err
	}

	if title != "" {
		if err := a.repo.SetTitle(t.ID, title); err != nil {
			return err
		}
	}
	if description != "" {
		if err := a.repo.SetDescription(t.ID, description); err != nil {
			return err
		}
	}
	return a.Reload()
}

// SetCategory groups a root story under a category, or — with cat empty —
// ungroups it. A task that is not a root is ErrNotRoot: what groups it is the
// story above it, and a category of its own would never be read.
//
// The old category is taken off in the same write that puts the new one on, so
// a story is never under two headers at once. The board is reloaded before
// SetCategory returns.
func (a *App) SetCategory(ref, cat string) error {
	cat, err := checkCategory(cat)
	if err != nil {
		return err
	}

	t, err := a.board.Resolve(ref)
	if err != nil {
		return err
	}
	if t.ParentID != "" {
		return ErrNotRoot
	}

	var add, remove []string
	if cat != "" {
		add = []string{task.CatPrefix + cat}
	}
	// Asking for the category the story already has is not a removal: naming
	// the same label on both sides would take it off, since SetLabels drops
	// the redundant add and keeps the removal that has an effect.
	if t.Cat != "" && t.Cat != cat {
		remove = []string{task.CatPrefix + t.Cat}
	}
	if err := a.repo.SetLabels(t.ID, add, remove); err != nil {
		return err
	}
	return a.Reload()
}
