package cli

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// What the shell offers on Tab. Each function here filters by the word typed
// so far, never offers file names, and offers nothing when the board cannot
// be read: an error printed during completion would land in the prompt.

const noFileNames = cobra.ShellCompDirectiveNoFileComp

// completeFlag has the shell offer f's candidates as the value of a flag.
func completeFlag(cmd *cobra.Command, flag string, f cobra.CompletionFunc) {
	if err := cmd.RegisterFlagCompletionFunc(flag, f); err != nil {
		panic(fmt.Sprintf("completion of --%s: %v", flag, err)) // no such flag
	}
}

// boardForCompletion is the board, or nil when it cannot be read. It forgets
// the app it opened, so that Run warns about nothing the board holds.
func (e *env) boardForCompletion() *task.Board {
	a, err := e.open()
	if err != nil {
		return nil
	}
	defer func() {
		_ = a.Close()
		e.opened = nil
	}()
	return a.Board()
}

// completeRefs offers the open tasks the arguments do not name yet, as long
// as there are fewer than limit arguments; 0 is no limit.
func (e *env) completeRefs(limit int) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if limit > 0 && len(args) >= limit {
			return nil, noFileNames
		}
		return openTasks(e.boardForCompletion(), args, toComplete), noFileNames
	}
}

// completeParent offers the open tasks for --parent. With exceptArgs the
// arguments are refs of tasks that cannot be their own parent.
func (e *env) completeParent(exceptArgs bool) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if !exceptArgs {
			args = nil
		}
		return openTasks(e.boardForCompletion(), args, toComplete), noFileNames
	}
}

// openTasks is the open tasks of b, which may be nil, whose ref starts with
// prefix, each described by its title, but for those named refs name. The ref
// is the alias, or alias/id once prefix has the slash.
func openTasks(b *task.Board, named []string, prefix string) []cobra.Completion {
	if b == nil {
		return nil
	}
	skip := map[string]bool{}
	for _, ref := range named {
		if t, err := b.Lookup(ref); err == nil {
			skip[t.ID] = true
		}
	}
	var out []cobra.Completion
	for _, t := range b.Tasks {
		closed := t.Status == task.StatusDone || t.Status == task.StatusCancelled
		if closed || t.Unreadable != nil || skip[t.ID] {
			continue
		}
		ref := t.Alias
		if ref == "" {
			ref = t.ID
		}
		if strings.Contains(prefix, "/") {
			ref = render.HeaderRef(t)
		}
		if strings.HasPrefix(ref, prefix) {
			out = append(out, describe(ref, t.Title))
		}
	}
	slices.Sort(out)
	return out
}

// describe is the candidate ref with title beside it, on one line and
// without control characters.
func describe(ref, title string) string {
	words := strings.FieldsFunc(title, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
	return cobra.CompletionWithDesc(ref, strings.Join(words, " "))
}

// completeCategories offers the names of the categories.
func (e *env) completeCategories(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	b := e.boardForCompletion()
	if b == nil {
		return nil, noFileNames
	}
	var names []string
	for _, c := range b.Categories {
		names = append(names, c.Name)
	}
	return startingWith(names, toComplete), noFileNames
}

// completeCategoryArg is completeCategories for a command whose first
// argument alone is a category.
func (e *env) completeCategoryArg(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, noFileNames
	}
	return e.completeCategories(cmd, args, toComplete)
}

// completeLabels offers the labels tasks have, open or closed, that keep
// accepts; list says the value is a comma-separated list of them.
func (e *env) completeLabels(list bool, keep func(label string) bool) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		b := e.boardForCompletion()
		if b == nil {
			return nil, noFileNames
		}
		var labels []string
		for _, t := range b.Tasks {
			for _, l := range t.Labels {
				if !task.IsReserved(l) && keep(l) {
					labels = append(labels, l)
				}
			}
		}
		slices.Sort(labels)
		labels = slices.Compact(labels)
		if list {
			return nextItems(labels, toComplete), noFileNames
		}
		return startingWith(labels, toComplete), noFileNames
	}
}

// completeStatuses offers the statuses, in a comma-separated list. It does
// not read the board.
func completeStatuses(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	var names []string
	for s := task.StatusPending; s <= task.StatusCancelled; s++ {
		names = append(names, s.String())
	}
	return nextItems(names, toComplete), noFileNames
}

// startingWith is the names that start with prefix.
func startingWith(names []string, prefix string) []cobra.Completion {
	var out []cobra.Completion
	for _, n := range names {
		if strings.HasPrefix(n, prefix) {
			out = append(out, n)
		}
	}
	return out
}

// nextItems completes the last item of the comma-separated list typed so
// far with the names the list does not hold yet. The shell replaces the whole
// word, so each candidate repeats the items before it.
func nextItems(names []string, typed string) []cobra.Completion {
	before, item := lastItem(typed)
	have := strings.Split(before, ",")
	var out []cobra.Completion
	for _, n := range startingWith(names, item) {
		if !slices.Contains(have, n) {
			out = append(out, before+n)
		}
	}
	return out
}

// lastItem splits a comma-separated list after its last comma.
func lastItem(list string) (before, item string) {
	i := strings.LastIndex(list, ",") + 1
	return list[:i], list[i:]
}
