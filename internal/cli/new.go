package cli

import (
	"errors"
	"fmt"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

func newNewCmd(e *env) *cobra.Command {
	var cat, desc string

	cmd := &cobra.Command{
		Use:   "new <title>",
		Short: "Create a story",
		Long: "Create a root story and print it in context.\n\n" +
			"A story is the top of the tree; use `tasker add` to put tasks beneath it.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCreate(e, "", args[0], desc, cat, "created")
		},
	}

	cmd.Flags().StringVar(&cat, "cat", "", "category to group the story under")
	cmd.Flags().StringVar(&desc, "desc", "", "description of the story")

	return cmd
}

func newAddCmd(e *env) *cobra.Command {
	var desc string

	cmd := &cobra.Command{
		Use:   "add <parent> <title>",
		Short: "Create a task beneath another",
		Long: "Create a task beneath <parent> and print it in context.\n\n" +
			"<parent> is an alias, a task id, or an unambiguous id prefix. A category\n" +
			"is accepted too, when <parent> names no task: the new task is then a root\n" +
			"story in it. Tasks nest without a depth limit.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCreate(e, args[0], args[1], desc, "", "added")
		},
	}

	cmd.Flags().StringVar(&desc, "desc", "", "description of the task")

	return cmd
}

// runCreate is the body both new and add share: they differ only in whether a
// parent was named, whether a category may be given, and the verb the headline
// reads with.
//
// The parent reference is resolved here rather than in app, so that a mistyped
// ref gets the same message it gets from every other command; app is handed the
// id that resolution settled on.
func runCreate(e *env, parentRef, title, desc, cat, verb string) (err error) {
	a, err := app.Open(e.dir)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	if parentRef != "" {
		id, err := parentOrCategory(a.Board(), parentRef)
		if err != nil {
			return err
		}
		parentRef = id
	}

	created, err := a.Create(title, parentRef, desc, cat)
	if created == nil {
		return err
	}
	// From here err is a failure after the task was made: it is reported
	// with the task, not instead of it.

	o := render.Options{Color: e.color(), Highlight: map[string]bool{created.Task.ID: true}}
	fmt.Fprint(e.stdout, render.Headline(created.Task, verb, o))
	if created.ReclaimedFrom != nil {
		fmt.Fprint(e.stdout, render.Reclaimed(created.Task.Alias, created.ReclaimedFrom, o))
	}
	fmt.Fprint(e.stdout, render.Context(a.Board(), []*task.Task{created.Task}, o))
	return err
}

// parentOrCategory is the id of the task ref names, or, when it names no task
// but does name a category, the category's id: a task always wins. A ref that
// is neither reads as an unknown task, the common case, while an ambiguous
// category is reported as such.
func parentOrCategory(b *task.Board, ref string) (string, error) {
	t, terr := resolve(b, ref)
	if terr == nil {
		return t.ID, nil
	}
	if _, err := b.Resolve(ref); !errors.Is(err, task.ErrNotFound) {
		return "", terr
	}
	c, cerr := resolveCategory(b, ref)
	if cerr == nil {
		return c.ID, nil
	}
	var missing *task.CategoryNotFoundError
	if errors.As(cerr, &missing) {
		return "", terr
	}
	return "", cerr
}
