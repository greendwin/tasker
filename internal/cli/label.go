package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// errNothingToLabel refuses a label run that names no label to add or remove,
// for the reason ErrNothingToEdit refuses an edit with no field.
var errNothingToLabel = errors.New("tasker: nothing to label: pass --add or --remove")

func newLabelCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "label <ref>... [--add a,b] [--remove c]",
		Short: "Add or remove labels on tasks",
		Long: "Add or remove labels on one or more tasks and print them in context.\n\n" +
			"A label has no spaces or commas and does not start with t:. Adding a label a\n" +
			"task has, or removing one it lacks, changes nothing. Every label is checked\n" +
			"before any task is written.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLabel(e, args, labelFlag(cmd, "add"), labelFlag(cmd, "remove"))
		},
	}
	cmd.Flags().StringArray("add", nil, "labels to add, comma separated")
	cmd.Flags().StringArray("remove", nil, "labels to remove, comma separated")
	return cmd
}

// labelFlag is the labels a repeated flag holds, each value split on commas.
// An empty element is kept, so that validation refuses `a,,b` as an empty
// label instead of it being silently dropped.
func labelFlag(cmd *cobra.Command, name string) []string {
	values, _ := cmd.Flags().GetStringArray(name)
	var out []string
	for _, v := range values {
		out = append(out, strings.Split(v, ",")...)
	}
	return out
}

func runLabel(e *env, refs, add, remove []string) (err error) {
	if len(add) == 0 && len(remove) == 0 {
		return errNothingToLabel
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

	if err := a.CheckLabels(add, remove); err != nil {
		return err
	}
	return e.command(a, func() (render.Summary, error) {
		return labelRun(e, a, refs, add, remove)
	})
}

func labelRun(e *env, a *app.App, refs, add, remove []string) (render.Summary, error) {
	none := render.Summary{}
	// Two refs for one task are one task: it is labelled and reported once.
	var ids []string
	var named []*task.Task
	for _, ref := range refs {
		id, err := identify(a, ref)
		if err != nil {
			return none, err
		}
		if slices.Contains(ids, id) {
			continue
		}
		ids = append(ids, id)
		named = append(named, a.Board().Tasks[id])
	}
	summary := render.Summary{Verb: "label", Named: named}

	changed := make([]bool, len(ids))
	for i, id := range ids {
		c, err := a.SetLabels(id, add, remove)
		if readBackFailed(err) {
			// The write landed but the board was not read back: headlines
			// only, no tree off a stale board.
			for _, t := range named[:i+1] {
				fmt.Fprint(e.stdout, render.Headline(t, "labelled", render.Options{Color: e.color()}))
			}
			return summary, err
		}
		if err != nil {
			return none, err
		}
		changed[i] = c
	}
	for i, id := range ids {
		if err := printUpdated(e, a, id, changed[i], "labelled", "labels already up to date"); err != nil {
			return summary, err
		}
	}
	return summary, nil
}
