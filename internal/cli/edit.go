package cli

import (
	"fmt"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/editor"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

func newEditCmd(e *env) *cobra.Command {
	var title, desc string

	cmd := &cobra.Command{
		Use:   "edit <ref>",
		Short: "Change a task's title or description",
		Long: "Change the title or the description of a task and print it in context.\n\n" +
			"<ref> is an alias, a task id, or an unambiguous id prefix. A flag that is\n" +
			"not given leaves its field as it was. With neither flag, the task opens in\n" +
			"git's editor: the first line is the title, the rest the description. An\n" +
			`empty --desc "" clears the description.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEdit(e, args[0], given(cmd, "title", title), given(cmd, "desc", desc))
		},
	}

	cmd.Flags().StringVar(&title, "title", "", "new title")
	cmd.Flags().StringVar(&desc, "desc", "", "new description")

	return cmd
}

func newCatCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "cat <ref> [<slug>]",
		Short: "Set or clear a story's category",
		Long: "Group a story under a category and print it in context.\n\n" +
			"<ref> is an alias, a task id, or an unambiguous id prefix. With no <slug>\n" +
			"the story is ungrouped. Only a root story has a category: a task beneath\n" +
			"one is grouped by the story above it.",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cat := ""
			if len(args) == 2 {
				cat = args[1]
			}
			return runCat(e, args[0], cat)
		},
	}
}

// given is the value of a string flag the reader actually typed, or nil when
// the flag was not given at all. It is what tells `--desc ""`, which empties a
// description, apart from a run that named no description: a flag's value
// cannot say that on its own, since the empty string is also what a flag holds
// when it was never mentioned.
func given(cmd *cobra.Command, name, value string) *string {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	return &value
}

func runEdit(e *env, ref string, title, desc *string) (err error) {
	a, err := app.Open(e.dir)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	id, err := identify(a, ref)
	if err != nil {
		return err
	}
	if title == nil && desc == nil && interactive() {
		if title, desc, err = editInEditor(e, a.Board().Tasks[id]); err != nil {
			return err
		}
		if title == nil && desc == nil {
			return printUpdated(e, a, id, false)
		}
	}
	changed, err := a.Edit(id, title, desc)
	if err != nil {
		return err
	}
	return printUpdated(e, a, id, changed)
}

// editInEditor opens t in the editor and returns the fields the reader
// changed there, nil for one left as it was. Only a changed field is handed
// on, so a field someone else rewrote while the editor was open is not put
// back to what the editor started from.
func editInEditor(e *env, t *task.Task) (title, desc *string, err error) {
	text, err := runEditor(e.dir, editorText(t.Title, t.Description))
	if err != nil {
		return nil, nil, err
	}
	newTitle, newDesc := parseEditorText(text)
	if newTitle != t.Title {
		title = &newTitle
	}
	if newDesc != editor.Clean(t.Description) {
		desc = &newDesc
	}
	return title, desc, nil
}

func runCat(e *env, ref, cat string) (err error) {
	a, err := app.Open(e.dir)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	id, err := identify(a, ref)
	if err != nil {
		return err
	}
	changed, err := a.MoveToCategory(id, cat)
	if err != nil {
		return err
	}
	return printUpdated(e, a, id, changed)
}

// identify is the id the reference settles on, so that the write and the tree
// printed afterwards are about the same task. The reference is resolved here,
// before the write, so that a mistyped one reads the way it reads everywhere
// else; app is handed the id, which stays valid across the reload the write
// makes.
func identify(a *app.App, ref string) (string, error) {
	t, err := resolve(a.Board(), ref)
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// printUpdated is what edit and cat report: the headline every mutating verb
// opens with, then the task in context. The task is read off the board the
// write left behind, so the tree shows the edit.
//
// A command that found the task already as asked says so and marks nothing:
// "<<<" says this command changed that row, the way `tasker start` on a task
// already in progress draws it without marking it. The tree is still printed —
// the reader asked to see the task, and it is the same tree either way.
func printUpdated(e *env, a *app.App, id string, changed bool) error {
	edited, ok := a.Board().Tasks[id]
	if !ok {
		return fmt.Errorf("tasker: the task %s is no longer in the repository it was written to", id)
	}

	o := render.Options{Color: e.color()}
	verb := "was already up to date"
	if changed {
		verb = "updated"
		o.Highlight = map[string]bool{id: true}
	}

	fmt.Fprint(e.stdout, render.Headline(edited, verb, o))
	fmt.Fprint(e.stdout, render.Context(a.Board(), []*task.Task{edited}, o))
	return nil
}
