package cli

import (
	"errors"
	"fmt"

	"github.com/greendwin/tasker/internal/task"
)

// resolveCategory is (*task.Board).ResolveCategory. The model's category
// errors already quote the reference and say what to type instead, so they
// pass through unchanged; it exists so every command reaches categories the
// way it reaches tasks, through this file.
func resolveCategory(b *task.Board, ref string) (*task.Category, error) {
	return b.ResolveCategory(ref)
}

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
	return nil, refError(ref, err)
}

// lookup is resolve for a command that only reads: a ref naming a stub
// returns the stub rather than refusing it, so view and list can show it.
func lookup(b *task.Board, ref string) (*task.Task, error) {
	t, err := b.Lookup(ref)
	if err == nil {
		return t, nil
	}
	return nil, refError(ref, err)
}

// refError words a failed b.Resolve(ref) for the reader: the candidates of an
// ambiguous prefix, or that nothing matched.
func refError(ref string, err error) error {
	var ambiguous *task.AmbiguousError
	switch {
	case errors.As(err, &ambiguous):
		return fmt.Errorf("%q matches more than one task: %s", ref, ambiguous.Candidates())
	case errors.Is(err, task.ErrNotFound):
		return fmt.Errorf("no task matching %q", ref)
	default:
		return err
	}
}
