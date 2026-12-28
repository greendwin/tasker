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
	"github.com/spf13/pflag"
)

// errNothingToLabel refuses a label run that names no label to add or remove,
// for the reason ErrNothingToEdit refuses an edit with no field.
var errNothingToLabel = errors.New("tasker: nothing to label: pass --add or --remove")

func newLabelCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "label <ref>... [--add a,b] [--remove c]",
		Short: "Add or remove labels on tasks",
		Long: "Add or remove labels on one or more tasks and print them in context.\n\n" +
			"A label added is not empty, has no whitespace, comma or control character and\n" +
			"does not start with t:. Removal accepts any label but t: ones, so labels\n" +
			"imported with spaces can go; a value such as a,b is one label there when a task\n" +
			"named has exactly that label. Adding a label a task has, or removing one it\n" +
			"lacks, changes nothing. Every label is checked before any task is written.",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: e.completeRefs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLabel(e, args, splitLabels(flagValues(cmd, "add")), flagValues(cmd, "remove"))
		},
	}
	cmd.Flags().StringArray("add", nil, "labels to add, comma separated")
	cmd.Flags().StringArray("remove", nil, "labels to remove, comma separated")
	completeFlag(cmd, "add", e.completeLabels(true, func(l string) bool { return task.ValidateLabel(l) == nil }))
	completeFlag(cmd, "remove", e.completeLabels(true, func(l string) bool { return !strings.Contains(l, ",") }))
	return cmd
}

// flagValues is the values of a repeated flag, as typed. GetStringArray would
// drop a lone empty one.
func flagValues(cmd *cobra.Command, name string) []string {
	return cmd.Flags().Lookup(name).Value.(pflag.SliceValue).GetSlice()
}

// splitLabels is the labels in values, each split on commas. An empty element
// is kept, so that validation refuses `a,,b` as an empty label instead of it
// being silently dropped.
func splitLabels(values []string) []string {
	var out []string
	for _, v := range values {
		out = append(out, strings.Split(v, ",")...)
	}
	return out
}

// labelsToRemove is splitLabels, but a value that is exactly a label of one of
// the tasks refs name stays whole: tasker adds no label with a comma, yet an
// import can bring one. A ref that names no task is refused later.
func labelsToRemove(b *task.Board, refs, values []string) []string {
	has := map[string]bool{}
	for _, ref := range refs {
		if t, err := resolve(b, ref); err == nil {
			for _, l := range t.Labels {
				has[l] = true
			}
		}
	}
	var out []string
	for _, v := range values {
		if has[v] {
			out = append(out, v)
		} else {
			out = append(out, splitLabels([]string{v})...)
		}
	}
	return out
}

// runLabel is the body of `tasker label`: add is the labels to add, removals
// the values of --remove as typed.
func runLabel(e *env, refs, add, removals []string) (err error) {
	if len(add) == 0 && len(removals) == 0 {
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

	remove := labelsToRemove(a.Board(), refs, removals)
	if err := a.CheckLabels(add, remove); err != nil {
		return err
	}
	return e.command(a, func() (render.Summary, error) {
		return labelRun(e, a, refs, add, remove)
	})
}

func labelRun(e *env, a *app.App, refs, add, remove []string) (render.Summary, error) {
	return labelEach(e, a, "label", refs, labelVerbs{"labelled", "labels already up to date"},
		func(*task.Task) ([]string, []string) { return add, remove })
}

// labelVerbs are the headline words of a labelling command: done for a task
// it changed, unchanged for one it found as asked.
type labelVerbs struct{ done, unchanged string }

// labelEach sets labels on each task the refs name, once each, with what
// plan makes of its add and remove lists, and prints them in context. After a
// failure only the tasks it changed are named. It is the loop `label`, `todo`
// and `untodo` share.
func labelEach(e *env, a *app.App, verb string, refs []string, words labelVerbs, plan func(*task.Task) (add, remove []string)) (render.Summary, error) {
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
	summary := render.Summary{Verb: verb, Named: named}

	o := render.Options{Color: e.color(), Highlight: map[string]bool{}}
	changed := make([]bool, len(ids))
	for i, id := range ids {
		add, remove := plan(named[i])
		c, err := a.SetLabels(id, add, remove)
		changed[i] = c
		if err != nil {
			// Headlines only: after a failed read-back a tree would come off
			// a stale board. A task whose labels were already as asked is
			// not reported.
			for j, t := range named[:i+1] {
				if changed[j] {
					fmt.Fprint(e.stdout, render.Headline(a.Board(), t, words.done, o))
				}
			}
			return summary, err
		}
	}
	if len(ids) == 1 {
		return summary, printUpdated(e, a, ids[0], changed[0], words.done, words.unchanged)
	}
	var lines []headline
	for i, t := range named {
		action := words.unchanged
		if changed[i] {
			action = words.done
			o.Highlight[t.ID] = true
		}
		lines = append(lines, headline{render.Headline(a.Board(), t, action, o), changed[i]})
	}
	printTree(e, a.Board(), tasksOf(a.Board(), ids), printHeadlines(e, lines, nil), o)
	return summary, nil
}
