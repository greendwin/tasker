package cli

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func newNewCmd(e *env) *cobra.Command {
	var cat, desc string
	var edit bool

	cmd := &cobra.Command{
		Use:   "new <title>",
		Short: "Create a story",
		Long: "Create a root story and print it in context.\n\n" +
			"A story is the top of the tree; use `tasker add` to put tasks beneath it.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCreate(e, "", args[0], desc, cat, "created", edit)
		},
	}

	cmd.Flags().StringVar(&cat, "cat", "", "category to group the story under")
	completeFlag(cmd, "cat", e.completeCategories)
	descFlag(cmd, &desc, "description of the story")
	editorFlag(cmd, &edit)

	return cmd
}

func newAddCmd(e *env) *cobra.Command {
	var desc string
	var edit bool

	cmd := &cobra.Command{
		Use:   "add <parent> <title>",
		Short: "Create a task beneath another",
		Long: "Create a task beneath <parent> and print it in context.\n\n" +
			"<parent> is an alias, a task id, an unambiguous id prefix, or alias/id as\n" +
			"view prints it. A category is accepted too, when <parent> names no task:\n" +
			"the new task is then a root story in it. Tasks nest without a depth limit.",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: e.completeAddParent,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCreate(e, args[0], args[1], desc, "", "added", edit)
		},
	}

	descFlag(cmd, &desc, "description of the task")
	editorFlag(cmd, &edit)

	return cmd
}

// descFlag is --desc with its short -d, and --details, the old tasker's name
// for it, accepted as a hidden spelling: the flag set normalises it to desc,
// so it never shows in help.
func descFlag(cmd *cobra.Command, desc *string, usage string) {
	cmd.Flags().StringVarP(desc, "desc", "d", "", usage)
	cmd.Flags().SetNormalizeFunc(func(_ *pflag.FlagSet, name string) pflag.NormalizedName {
		if name == "details" {
			name = "desc"
		}
		return pflag.NormalizedName(name)
	})
}

// editorFlag is -e/--editor on new and add: create the task, then open it in
// git's editor.
func editorFlag(cmd *cobra.Command, edit *bool) {
	cmd.Flags().BoolVarP(edit, "editor", "e", false, "open the new task in git's editor")
}

// errNoTerminal refuses -e when no one is at a terminal to work the editor,
// before anything is created.
var errNoTerminal = errors.New("tasker: -e needs a terminal to run the editor")

// runCreate is the body both new and add share: they differ only in whether a
// parent was named, whether a category may be given, and the verb the headline
// reads with.
//
// The parent reference is resolved here rather than in app, so that a mistyped
// ref gets the same message it gets from every other command; app is handed the
// id that resolution settled on.
//
// With edit the task opens in the editor once it exists, and the fields
// changed there are written before it is printed.
func runCreate(e *env, parentRef, title, desc, cat, verb string, edit bool) (err error) {
	if edit && !interactive() {
		return errNoTerminal
	}
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	return e.command(a, func() (render.Summary, error) {
		return createRun(e, a, parentRef, title, desc, cat, verb, edit)
	})
}

// createRun is runCreate inside its command. The summary names the task made,
// by the title it ends with, and its parent when one was given.
func createRun(e *env, a *app.App, parentRef, title, desc, cat, verb string, edit bool) (render.Summary, error) {
	var target string
	if parentRef != "" {
		id, err := parentOrCategory(a.Board(), parentRef)
		if err != nil {
			return render.Summary{}, err
		}
		parentRef = id
		if p := a.Board().Tasks[id]; p != nil {
			target = "under " + render.HeaderRef(p)
		}
	}

	created, err := a.Create(title, parentRef, desc, cat)
	if created == nil {
		return render.Summary{}, err
	}
	if created.Task == nil {
		// The task was not made, but the ancestors pulled back for it were:
		// they are drawn marked, with no headline for a task that is not there.
		o := render.Options{Color: e.color(), Highlight: setOf(idsOf(created.Pulled))}
		if readBackFailed(err) {
			printPulledBack(e, a.Board(), created.Pulled, o)
			return render.Summary{}, err
		}
		fmt.Fprint(e.stdout, render.Context(a.Board(), created.Pulled, o))
		return render.Summary{}, err
	}
	// From here err is a failure after the task was made: it is reported
	// with the task, not instead of it.
	if readBackFailed(err) {
		// The board is as it was before the write: the task cannot be found
		// to edit or to draw, and is reported by the copy Create returned.
		o := render.Options{Color: e.color()}
		fmt.Fprint(e.stdout, render.Headline(a.Board(), created.Task, verb, o))
		if created.ReclaimedFrom != nil {
			fmt.Fprint(e.stdout, render.Reclaimed(created.Task.Alias, created.ReclaimedFrom, o))
		}
		printPulledBack(e, a.Board(), created.Pulled, o)
		return createSummary(created, target), err
	}
	if err == nil && edit {
		err = editCreated(e, a, created.Task.ID)
	}
	if t := a.Board().Tasks[created.Task.ID]; t != nil {
		created.Task = t
	}

	// The ancestors the new task pulled back are marked beside it, and drawn
	// with it in context.
	highlight := setOf(append([]string{created.Task.ID}, idsOf(created.Pulled)...))
	o := render.Options{Color: e.color(), Highlight: highlight}
	fmt.Fprint(e.stdout, render.Headline(a.Board(), created.Task, verb, o))
	if created.ReclaimedFrom != nil {
		fmt.Fprint(e.stdout, render.Reclaimed(created.Task.Alias, created.ReclaimedFrom, o))
	}
	fmt.Fprint(e.stdout, render.Context(a.Board(), append([]*task.Task{created.Task}, created.Pulled...), o))

	return createSummary(created, target), err
}

// createSummary names the task made, by the title it ends with, and the
// ancestors it pulled back.
func createSummary(created *app.Creation, target string) render.Summary {
	summary := render.Summary{
		Verb:   "new",
		Named:  []*task.Task{created.Task},
		Words:  []string{strconv.Quote(created.Task.Title)},
		Target: target,
	}
	if len(created.Pulled) > 0 {
		summary.Also = []render.SummaryGroup{{Label: "pulled back", Tasks: created.Pulled}}
	}
	return summary
}

// editCreated opens the task just made in the editor and writes what changed.
// Ctrl+C acts as usual while the editor is open; one that came before keeps it
// closed, and the task stays as it was made.
func editCreated(e *env, a *app.App, id string) error {
	a.LetGo()
	if interrupt.Left() != nil {
		return nil
	}
	title, desc, err := editInEditor(e, a.Board().Tasks[id])
	if err != nil || (title == nil && desc == nil) {
		return err
	}
	_, err = a.Edit(id, title, desc)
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
