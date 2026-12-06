package cli

import (
	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
)

// tuiSource is what the TUI writes through: *app.App, whose methods the
// tui.Source interface takes as they are, except Create, which flattens the
// *app.Creation, and Move, which drops the ancestors it pulled back, so that
// package tui need not know the type.
type tuiSource struct{ *app.App }

// Create wraps app.Create, returning the new task and the task that lost an
// alias to it, if any.
func (s tuiSource) Create(title, parentRef, description, cat string) (created, reclaimedFrom *task.Task, err error) {
	c, err := s.App.Create(title, parentRef, description, cat)
	if c == nil {
		return nil, nil, err
	}
	return c.Task, c.ReclaimedFrom, err
}

// Move wraps app.Move for tui.Source: whether anything was written. The
// ancestors it pulled back are on the reloaded board the TUI redraws from.
func (s tuiSource) Move(ref, parentRef string) (bool, error) {
	moved, _, err := s.App.Move(ref, parentRef)
	return moved, err
}
