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
			"<ref> is an alias, a task id, an unambiguous id prefix, or alias/id as\n" +
			"view prints it. A flag that is not given leaves its field as it was. With\n" +
			"neither flag, the task opens in git's editor as \"# title\", a blank line,\n" +
			"then the description; deleting the \"# \" line keeps the title. An empty\n" +
			"--desc \"\" clears the description.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: e.completeRefs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEdit(e, args[0], given(cmd, "title", title), given(cmd, "desc", desc))
		},
	}

	cmd.Flags().StringVarP(&title, "title", "t", "", "new title")
	descFlag(cmd, &desc, "new description")

	return cmd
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
		return editRun(e, a, ref, title, desc)
	})
}

// editRun is runEdit inside its command: with the editor open in it, the
// squash lands on top of any commit a concurrent writer made meanwhile.
func editRun(e *env, a *app.App, ref string, title, desc *string) (render.Summary, error) {
	none := render.Summary{}
	id, err := identify(a, ref)
	if err != nil {
		return none, err
	}
	named := a.Board().Tasks[id]
	summary := render.Summary{Verb: "edit", Named: []*task.Task{named}}
	if title == nil && desc == nil && interactive() {
		if title, desc, err = editInEditor(e, named); err != nil {
			return none, err
		}
		if title == nil && desc == nil {
			return summary, printUpdated(e, a, id, false, "updated", "was already up to date")
		}
	}
	changed, err := a.Edit(id, title, desc)
	if readBackFailed(err) {
		// The edit landed but the board was not read back: the headline says
		// so, and no tree is drawn off the board as it was.
		fmt.Fprint(e.stdout, render.Headline(a.Board(), named, "updated", render.Options{Color: e.color()}))
		return summary, err
	}
	if err != nil {
		return none, err
	}
	return summary, printUpdated(e, a, id, changed, "updated", "was already up to date")
}

// editInEditor opens t in the editor and returns the fields the reader
// changed there, nil for one left as it was. Only a changed field is handed
// on, so a field someone else rewrote while the editor was open is not put
// back to what the editor started from.
func editInEditor(e *env, t *task.Task) (title, desc *string, err error) {
	text, err := runEditor(e.dir, editor.TaskText(t.Title, t.Description))
	if err != nil {
		return nil, nil, err
	}
	newTitle, hasTitle, newDesc := editor.ParseTaskText(text)
	if hasTitle && newTitle != t.Title {
		title = &newTitle
	}
	if newDesc != editor.Clean(t.Description) {
		desc = &newDesc
	}
	return title, desc, nil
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

// printUpdated is what edit and label report: a headline, then the task in
// context. The headline carries done when the command changed the task and
// unchanged when it found the task already as asked. The task is read off the
// board the write left behind, so the tree shows the edit.
//
// A command that found the task already as asked says so and marks nothing:
// "<<<" says this command changed that row, the way `tasker start` on a task
// already in progress draws it without marking it. The tree is still printed —
// the reader asked to see the task, and it is the same tree either way.
func printUpdated(e *env, a *app.App, id string, changed bool, done, unchanged string) error {
	edited, ok := a.Board().Tasks[id]
	if !ok {
		return fmt.Errorf("tasker: the task %s is no longer in the repository it was written to", id)
	}

	o := render.Options{Color: e.color()}
	verb := unchanged
	if changed {
		verb = done
		o.Highlight = map[string]bool{id: true}
	}

	fmt.Fprint(e.stdout, render.Headline(a.Board(), edited, verb, o))
	fmt.Fprint(e.stdout, render.Context(a.Board(), []*task.Task{edited}, o))
	return nil
}
