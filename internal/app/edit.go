package app

import (
	"errors"
)

var (
	// ErrNothingToEdit reports an edit that named no field to change. It is a
	// refusal rather than a silent success because a command that writes
	// nothing and reports a task updated is indistinguishable from one whose
	// flag was spelled wrong.
	ErrNothingToEdit = errors.New("tasker: nothing to edit: pass --title or --desc")
)

// Edit changes a task's title, its description, or both, and reports whether
// anything was written.
//
// A nil field is one the caller was not asked to change, so the two can be set
// independently; an edit that names neither is ErrNothingToEdit. A field given
// the empty string was named: an empty description clears the description,
// which is the only way back for a user who pasted the wrong text into it. An
// empty title is still refused — a task has to be readable as a row.
//
// A field given the text it already holds is not a change: nothing is written
// and false is returned, which is what lets the caller report the task as it is
// rather than claim an edit that never happened — the same promise SetStatus
// keeps by returning no tasks. Clearing a description that is already empty
// takes that same path.
//
// Both fields are validated before either is written, so a refused edit leaves
// the task exactly as it was. They are separate writes, and a failure between
// them leaves the title written and the description not — the error says which
// field it was.
//
// The board is reloaded before Edit returns, so the caller reads the task back
// as it now is.
func (a *App) Edit(ref string, title, description *string) (bool, error) {
	if title == nil && description == nil {
		return false, ErrNothingToEdit
	}

	if title != nil {
		checked, err := checkTitle(*title)
		if err != nil {
			return false, err
		}
		title = &checked
	}
	if description != nil {
		checked, err := checkDescription(*description)
		if err != nil {
			return false, err
		}
		description = &checked
	}

	if _, err := a.Heal(); err != nil {
		return false, err
	}

	t, err := a.board.Resolve(ref)
	if err != nil {
		return false, err
	}

	changed := false
	if title != nil && *title != t.Title {
		if err := a.repo.SetTitle(t.ID, *title); err != nil {
			return false, err
		}
		changed = true
	}
	if description != nil && *description != t.Description {
		if err := a.repo.SetDescription(t.ID, *description); err != nil {
			return false, err
		}
		changed = true
	}
	if !changed {
		return false, nil
	}
	return true, a.reloadAfterWrite()
}
