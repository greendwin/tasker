package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// emptyBoard is what tasker prints in place of a tree that would have no
// rows in it. A tree of no rows renders to nothing at all, and "I have tasks,
// you showed me nothing" is the same defect whether the repository is empty
// or every task in it is filtered out.
const emptyBoard = "No tasks to show."

// errListSelectors refuses a list given more than one of refs, --rev and
// --todo: each picks what is shown, and they would disagree.
var errListSelectors = errors.New("tasker: give only one of <ref>..., --rev and --todo")

// scopeFlag is --todo's value: a string whose type pflag shows as "scope", so
// the help reads `--todo scope[=all]`.
type scopeFlag struct{ s *string }

func (f scopeFlag) String() string     { return *f.s }
func (f scopeFlag) Set(v string) error { *f.s = v; return nil }
func (f scopeFlag) Type() string       { return "scope" }

func newListCmd(e *env) *cobra.Command {
	var all, rev bool
	var todo string

	cmd := &cobra.Command{
		Use:   "list [<ref>...]",
		Short: "Print the task tree",
		Long: "Print every open task as a tree, grouped by category.\n\n" +
			"Closed tasks are hidden unless --all is given. With <ref>... only those\n" +
			"tasks are shown, with their subtasks and the tasks above them. With --rev\n" +
			"only the tasks awaiting review are shown, with the tasks above them. With --todo\n" +
			"only the tasks marked todo, in any scope, are shown, with the tasks above them;\n" +
			"--todo=<scope> shows those marked todo/<scope>. --todo --all also shows the\n" +
			"closed tasks still marked todo.",
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: e.completeRefs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			todoSet := cmd.Flags().Changed("todo")
			n := 0
			for _, on := range []bool{len(args) > 0, rev, todoSet} {
				if on {
					n++
				}
			}
			if n > 1 {
				if todoSet && todo == task.TodoAll && len(args) == 1 && !rev {
					return fmt.Errorf("%w\ndid you mean --todo=%s?", errListSelectors, args[0])
				}
				return errListSelectors
			}
			if todoSet {
				scope := todo
				if scope == task.TodoAll {
					scope = ""
				} else if err := task.ValidateLabel(task.TodoScope(scope)); err != nil {
					return err
				}
				return runListTodo(e, scope, all)
			}
			return runList(e, args, all, rev)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include closed tasks, and mark pending ones")
	cmd.Flags().BoolVar(&rev, "rev", false, "show only the tasks awaiting review")

	cmd.Flags().Var(scopeFlag{&todo}, "todo", "show only the tasks marked todo, or todo/<scope>")
	cmd.Flags().Lookup("todo").NoOptDefVal = task.TodoAll

	return cmd
}

// runListTodo prints the tasks marked todo, with the tasks above them.
func runListTodo(e *env, scope string, all bool) (err error) {
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()
	b := a.Board()
	set := render.TodoSet(b, scope, all)
	inSet := func(t *task.Task) bool { return set[t.ID] }
	fmt.Fprint(e.stdout, subsetText(b, set, inSet, all, emptyBoard, render.Options{Color: e.color()}))
	return nil
}

// runList is the pattern every later command follows: open the repository,
// do the work, and let the deferred Close report its own failure. Closing
// persists git-bug's on-disk cache index, so a dropped error here would exit
// 0 over a stale index — harmless to lose for a read, and not for a write.
// The named return is what lets Close speak without displacing a real error.
func runList(e *env, refs []string, all, rev bool) (err error) {
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	b, o := a.Board(), render.Options{Color: e.color()}
	switch {
	case rev:
		// Expanding a row under --rev shows the subtasks in review or
		// leading to one: the review set itself.
		set := render.ReviewSet(b)
		inSet := func(t *task.Task) bool { return set[t.ID] }
		fmt.Fprint(e.stdout, subsetText(b, set, inSet, false, noReview, o))
	case len(refs) > 0:
		roots := make([]*task.Task, 0, len(refs))
		for _, ref := range refs {
			t, err := lookup(b, ref)
			if err != nil {
				return err
			}
			roots = append(roots, t)
		}
		fmt.Fprint(e.stdout, subsetText(b, render.SubtreeSet(b, roots, all), render.FilterFor(all), all, emptyBoard, o))
	default:
		fmt.Fprint(e.stdout, listText(b, all, o))
	}
	return nil
}

// subsetText is the tree of vis, or empty, dimmed, when vis draws no row.
func subsetText(b *task.Board, vis map[string]bool, keep render.Filter, all bool, empty string, o render.Options) string {
	if out := render.Subset(b, vis, keep, all, o); strings.TrimSpace(out) != "" {
		return out
	}
	return render.NewStyles(o.Color).Count(empty) + "\n"
}

// listText is the whole output of one `tasker list`: the tree, or the empty
// notice when the tree holds no rows.
//
// Emptiness is read off the rendering rather than off the board, because
// which tasks reach the screen is the renderer's decision: without --all it
// hides closed tasks, and a board of nothing but closed tasks renders to an
// empty string. Every row carries a ref, so whitespace-only output means no
// row at all.
func listText(board *task.Board, all bool, opts render.Options) string {
	// The tree is rendered once. Rendering List and then overwriting it with
	// ListAll drew every row of a --all listing twice, the first time only to
	// throw the result away.
	var out string
	if all {
		out = render.ListAll(board, opts)
	} else {
		out = render.List(board, opts)
	}
	if strings.TrimSpace(out) != "" {
		return out
	}
	// Dimmed, like every other aside tasker prints. The newline stays
	// outside the styling so the line ends with no dangling escape.
	return render.NewStyles(opts.Color).Count(emptyBoard) + "\n"
}
