package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// noMatch is what a search prints when no task matches.
const noMatch = "No tasks match."

// errEmptySearch refuses a search that would list the whole board.
var errEmptySearch = errors.New("tasker: give a text or a filter to search by; `tasker list` prints every task")

func newSearchCmd(e *env) *cobra.Command {
	var all bool

	cmd := &cobra.Command{
		Use:   "search [<text>...]",
		Short: "Print the tasks that match a text or filters",
		Long: "Print the open tasks that match, with the tasks above them, as the tree list prints.\n\n" +
			"Every word of <text> must be found, in any case and order, in the title, the\n" +
			"alias or the description; comments are not searched. A word '#tag' finds the\n" +
			"tasks with a label that starts with tag; quote it, since # starts a comment in\n" +
			"the shell. '!word' and '!#tag' leave out the tasks that have the word or the\n" +
			"label, and '!#' those with any label; single quotes keep ! from the shell.\n\n" +
			"The filters narrow each other and the text. --status takes pending,\n" +
			"in-progress, in-review, done or cancelled; several, repeated or comma\n" +
			"separated, mean any of them. --label matches a label exactly; several mean all\n" +
			"of them. --parent finds the tasks below a task, at any depth.\n\n" +
			"Closed tasks are left out unless --all is given or --status asks for them.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// An empty value, such as an unset variable in a script, would
			// filter nothing or match nothing.
			labels, names := flagValues(cmd, "label"), splitLabels(flagValues(cmd, "status"))
			if anyBlank(labels) {
				return errors.New("tasker: --label is empty: give the label to search for")
			}
			if anyBlank(names) {
				return errors.New("tasker: --status is empty: give the status to search for")
			}
			statuses, err := task.ParseStatuses(names)
			if err != nil {
				return err
			}
			q := task.Query{
				Text:     strings.Join(args, " "),
				Statuses: statuses,
				Labels:   labels,
				All:      all,
			}
			return runSearch(e, q, changedFlag(cmd, "cat"), changedFlag(cmd, "parent"))
		},
	}
	cmd.Flags().StringArray("status", nil, "only tasks in one of these statuses, comma separated")
	cmd.Flags().StringArray("label", nil, "only tasks with this label; repeat to ask for several")
	cmd.Flags().String("cat", "", "only tasks of the stories in this category")
	cmd.Flags().String("parent", "", "only tasks below this one")
	cmd.Flags().BoolVar(&all, "all", false, "include closed tasks, and mark pending ones")
	completeFlag(cmd, "status", completeStatuses)
	completeFlag(cmd, "label", e.completeLabels(false, func(string) bool { return true }))
	completeFlag(cmd, "cat", e.completeCategories)
	completeFlag(cmd, "parent", e.completeSearchParent)
	return cmd
}

func anyBlank(values []string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return strings.TrimSpace(v) == "" })
}

// changedFlag is the value of a string flag that was given, even as "", or
// nil.
func changedFlag(cmd *cobra.Command, name string) *string {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	v, _ := cmd.Flags().GetString(name)
	return &v
}

// runSearch prints the tasks q matches, narrowed to the category and the
// parent that catRef and parentRef name, if any.
func runSearch(e *env, q task.Query, catRef, parentRef *string) (err error) {
	if q.Empty() && catRef == nil && parentRef == nil {
		return errEmptySearch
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

	b := a.Board()
	if catRef != nil {
		c, err := resolveCategory(b, *catRef)
		if err != nil {
			return err
		}
		q.Cat = c.ID
	}
	if parentRef != nil {
		p, err := resolve(b, *parentRef)
		if err != nil {
			return err
		}
		q.Parent = p.ID
	}
	set := render.MatchSet(b, q.Matcher(b))
	inSet := func(t *task.Task) bool { return set[t.ID] }
	fmt.Fprint(e.stdout, subsetText(b, set, inSet, q.All, noMatch, render.Options{Color: e.color()}))
	return nil
}
