package cli

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// What the shell offers on Tab. Each function here filters by the word typed
// so far, offers file names only where a path may stand, and offers nothing
// when the board cannot be read: an error printed during completion would land
// in the prompt.

const noFileNames = cobra.ShellCompDirectiveNoFileComp

// tasksFirst also keeps the shell from sorting categories in among the tasks.
const tasksFirst = noFileNames | cobra.ShellCompDirectiveKeepOrder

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
		return taskRows(e.boardForCompletion(), isOpen, args, toComplete), noFileNames
	}
}

// completeAnyRefs is completeRefs without a limit, for a command that closed
// tasks are named to as well. Those that lost their alias are left out: their
// ids would bury the rest.
func (e *env) completeAnyRefs(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	openOrAlias := func(t *task.Task) bool { return isOpen(t) || t.Alias != "" }
	return taskRows(e.boardForCompletion(), openOrAlias, args, toComplete), noFileNames
}

// completeSearchParent offers the open tasks for search --parent. The
// arguments of search are text, not refs.
func (e *env) completeSearchParent(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return taskRows(e.boardForCompletion(), isOpen, nil, toComplete), noFileNames
}

// completeAddParent offers what the first argument of add may name: an open
// task or a category.
func (e *env) completeAddParent(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, noFileNames
	}
	return e.completeMoveParent(cmd, args, toComplete)
}

// completeMoveParent offers what move --parent may name: an open task but
// for those moved, or a category.
func (e *env) completeMoveParent(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	b := e.boardForCompletion()
	return append(taskRows(b, isOpen, args, toComplete), categoryRows(b, nil, toComplete)...), tasksFirst
}

// completeOrder offers tasks and categories for the first argument of order,
// and then more of what that one is, as order does not mix them.
func (e *env) completeOrder(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return e.completeMoveParent(cmd, args, toComplete)
	}
	b := e.boardForCompletion()
	if b == nil {
		return nil, noFileNames
	}
	if c, err := categoryNamed(b, args[0]); err == nil && c != nil {
		return categoryRows(b, args, toComplete), tasksFirst
	}
	return taskRows(b, isOpen, args, toComplete), noFileNames
}

// completeFileNames leaves the word to the shell, which offers file names.
func completeFileNames(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveDefault
}

// completeAttach offers the open tasks, then file names, any number of them.
func (e *env) completeAttach(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) >= 1 {
		return completeFileNames(cmd, args, toComplete)
	}
	return e.completeRefs(1)(cmd, args, toComplete)
}

// completeFiles offers the open tasks, then the numbers of the task's files.
// The shell offers file names when none fits and --save may take a path.
func (e *env) completeFiles(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return e.completeRefs(1)(cmd, args, toComplete)
	}
	rows, directive := e.completeFileNumbers(cmd, args, toComplete)
	if cmd.Flags().Changed("save") {
		directive = cobra.ShellCompDirectiveDefault
	}
	return rows, directive
}

// completeFileNumbers offers the files of the task the first argument names,
// but for those the others name.
func (e *env) completeFileNumbers(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	b := e.boardForCompletion()
	if b == nil || len(args) == 0 {
		return nil, noFileNames
	}
	t, err := b.Lookup(args[0])
	if err != nil {
		return nil, noFileNames
	}
	var out []cobra.Completion
	for _, im := range t.Files {
		n := strconv.Itoa(im.Number)
		if !strings.HasPrefix(n, toComplete) || slices.Contains(args[1:], n) {
			continue
		}
		if name := render.StripControl(im.Name); name != "" {
			n = describe(n, name)
		}
		out = append(out, n)
	}
	return out, noFileNames | cobra.ShellCompDirectiveKeepOrder
}

func isOpen(t *task.Task) bool {
	return t.Status != task.StatusDone && t.Status != task.StatusCancelled
}

// taskRows is the tasks of b, which may be nil, that keep accepts and whose ref
// starts with prefix, each described by its title, but for stubs and those
// named refs name. The ref is the alias, or alias/id once prefix has the slash.
func taskRows(b *task.Board, keep func(*task.Task) bool, named []string, prefix string) []cobra.Completion {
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
		if t.Unreadable != nil || skip[t.ID] || !keep(t) {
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

// categoryRows is the categories of b, which may be nil, whose name starts
// with prefix, but for those named refs name. They get no description: with
// one, Cobra's bash script inserts the start that several share unescaped.
func categoryRows(b *task.Board, named []string, prefix string) []cobra.Completion {
	if b == nil {
		return nil
	}
	skip := map[string]bool{}
	for _, ref := range named {
		if c, err := resolveCategory(b, ref); err == nil {
			skip[c.ID] = true
		}
	}
	var out []cobra.Completion
	for _, c := range b.Categories {
		if !skip[c.ID] && strings.HasPrefix(c.Name, prefix) {
			out = append(out, c.Name)
		}
	}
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

// completeFileTypes offers the types of the files on the board, in a
// comma-separated list, but for those a list or a terminal cannot take.
func (e *env) completeFileTypes(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	names := []string{"all", "none"}
	if b := e.boardForCompletion(); b != nil {
		for _, t := range b.Tasks {
			for _, f := range t.Files {
				typ := app.FileType(f)
				if _, cleaned := t.CleanedAt(f); !cleaned && !strings.Contains(typ, ",") && render.StripControl(typ) == typ {
					names = append(names, typ)
				}
			}
		}
	}
	slices.Sort(names)
	return nextItems(slices.Compact(names), toComplete), noFileNames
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
