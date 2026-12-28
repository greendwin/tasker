package cli

import (
	"errors"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

func newTodoCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "todo <ref>... [--scope <s>]",
		Short: "Mark tasks todo",
		Long: "Add the todo label, or todo/<scope> with --scope, to one or more tasks and\n" +
			"print them in context. A task already marked is left as it is; without --scope,\n" +
			"that is one with any todo label.",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: e.completeRefs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			scope, _ := cmd.Flags().GetString("scope")
			return runTodo(e, args, scope, true)
		},
	}
	cmd.Flags().String("scope", "", "mark todo/<scope> instead of todo")
	return cmd
}

func newUntodoCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "untodo <ref>... [--scope <s>]",
		Short: "Clear the todo mark from tasks",
		Long: "Remove every todo label (todo and todo/*) from one or more tasks, or only\n" +
			"todo/<scope> with --scope, and print them in context.",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: e.completeRefs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			scope, _ := cmd.Flags().GetString("scope")
			return runTodo(e, args, scope, false)
		},
	}
	cmd.Flags().String("scope", "", "clear only todo/<scope>")
	return cmd
}

// errTodoAllReserved refuses --scope all: list --todo=all means every scope,
// so no task is marked todo/all.
var errTodoAllReserved = errors.New(`tasker: the scope "all" is reserved: list --todo=all means every scope`)

// runTodo marks (set) or clears the todo label on the tasks the refs name.
func runTodo(e *env, refs []string, scope string, set bool) (err error) {
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	if scope == task.TodoAll {
		return errTodoAllReserved
	}
	label := task.TodoScope(scope)
	if err := a.CheckLabels([]string{label}, nil); err != nil {
		return err
	}
	verb, words := "todo", labelVerbs{"marked todo", "already todo"}
	plan := func(t *task.Task) ([]string, []string) {
		if scope == "" && len(task.TodoLabels(t)) > 0 {
			return nil, nil // todo in some scope is todo
		}
		return []string{label}, nil
	}
	if !set {
		verb, words = "untodo", labelVerbs{"no longer todo", "not todo"}
		plan = func(t *task.Task) ([]string, []string) {
			if scope == "" {
				return nil, task.TodoLabels(t)
			}
			return nil, []string{label}
		}
	}
	return e.command(a, func() (render.Summary, error) {
		return labelEach(e, a, verb, refs, words, plan)
	})
}
