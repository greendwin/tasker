package cli

import (
	"errors"
	"fmt"

	"github.com/greendwin/tasker/internal/task"
)

// resolve is (*task.Board).Resolve with the message a person reads. The model
// reports what went wrong but not what was typed, and a reference failure is
// only actionable when it quotes the reference back and, when it was
// ambiguous, says what to type instead.
//
// Every command that takes a ref goes through here, so that a mistyped ref
// reads the same whichever command was given it.
func resolve(b *task.Board, ref string) (*task.Task, error) {
	t, err := b.Resolve(ref)
	if err == nil {
		return t, nil
	}

	var ambiguous *task.AmbiguousError
	switch {
	case errors.As(err, &ambiguous):
		return nil, fmt.Errorf("%q matches more than one task: %s", ref, ambiguous.Candidates())
	case errors.Is(err, task.ErrNotFound):
		return nil, fmt.Errorf("no task matching %q", ref)
	default:
		return nil, err
	}
}
