package cli

import (
	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
)

// tuiSource is what the TUI writes through: *app.App, whose methods the
// tui.Source interface takes as they are, except Create, which flattens the
// *app.Creation, so that package tui need not know the type.
type tuiSource struct{ *app.App }

// Create wraps app.Create, leaving out which task lost its alias to the new one.
func (s tuiSource) Create(title, parentRef, description, cat string) (created *task.Task, pulled []*task.Task, err error) {
	c, err := s.App.Create(title, parentRef, description, cat)
	if c == nil {
		return nil, nil, err
	}
	return c.Task, c.Pulled, err
}
