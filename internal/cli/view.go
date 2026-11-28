package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

func newViewCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "view <ref>",
		Short: "Print one task in full",
		Long: "Print one task with its description, labels, subtasks and comments.\n\n" +
			"<ref> is an alias, a task id, or an unambiguous id prefix.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runView(e, args[0])
		},
	}
}

// runView follows runList: the deferred Close reports its own failure through
// the named return, so a stale cache index never exits 0.
func runView(e *env, ref string) (err error) {
	a, err := app.Open(e.dir)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	t, err := resolve(a.Board(), ref)
	if err != nil {
		return err
	}

	fmt.Fprint(e.stdout, render.View(a.Board(), t, render.Options{Color: e.color()}))
	return nil
}

// resolve is (*task.Board).Resolve with the message a person reads. The model
// reports what went wrong but not what was typed, and a reference failure is
// only actionable when it quotes the reference back and, when it was
// ambiguous, says what to type instead.
func resolve(b *task.Board, ref string) (*task.Task, error) {
	t, err := b.Resolve(ref)
	if err == nil {
		return t, nil
	}

	var ambiguous *task.AmbiguousError
	switch {
	case errors.As(err, &ambiguous):
		return nil, fmt.Errorf("%q matches more than one task: %s", ref, candidates(ambiguous.Matches))
	case errors.Is(err, task.ErrNotFound):
		return nil, fmt.Errorf("no task matching %q", ref)
	default:
		return nil, err
	}
}

// candidates names every task an ambiguous reference matched, by the full id
// that would have named it unambiguously and the title that identifies it.
func candidates(matches []*task.Task) string {
	parts := make([]string, len(matches))
	for i, t := range matches {
		parts[i] = fmt.Sprintf("%s (%s)", t.ID, t.Title)
	}
	return strings.Join(parts, ", ")
}
