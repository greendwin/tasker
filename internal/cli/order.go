package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

func newOrderCmd(e *env) *cobra.Command {
	var front bool

	cmd := &cobra.Command{
		Use:   "order <anchor> <ref>...",
		Short: "Group siblings after an anchor",
		Long: "Group one or more tasks directly after an anchor among its siblings, and\n" +
			"print the run in context. Given only categories, order reorders\n" +
			"categories the same way; mixing tasks and categories is refused.\n\n" +
			"Each <ref> is an alias, a task id, an unambiguous id prefix, or alias/id\n" +
			"as view prints it. A task named from another parent is moved under the\n" +
			"anchor's parent, in the same operation that places it, under the same\n" +
			"cycle rule a move applies. With --front, every <ref> (there is no separate\n" +
			"anchor) is led to the front of the first one's sibling set instead.",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: e.completeRefs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runOrder(e, args, front)
		},
	}

	cmd.Flags().BoolVar(&front, "front", false, "move the named tasks to the front of their siblings instead")

	return cmd
}

// runOrder is the body of `tasker order`. Like runMove, every reference is
// resolved and checked before the first write: the anchor (or, with --front,
// the first reference's parent) is read first, and every other reference is
// validated against it with CheckMove before a.Order or a.OrderFront ever
// writes anything.
func runOrder(e *env, args []string, front bool) (err error) {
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
		return orderRun(e, a, args, front)
	})
}

// orderRun is runOrder inside its command. The summary names the tasks moved
// and what they were put after, "first" for --front; categories are named in
// Words.
func orderRun(e *env, a *app.App, args []string, front bool) (render.Summary, error) {
	none := render.Summary{}
	o := render.Options{Color: e.color()}

	if front {
		if names, cerr := namesCategory(a.Board(), args[0]); cerr != nil || names {
			if cerr != nil {
				return none, cerr
			}
			return runOrderCategories(e, a, "", args, o)
		}
		return runOrderFront(e, a, args, o)
	}

	if len(args) < 2 {
		return none, app.ErrNothingToOrder
	}

	if names, cerr := namesCategory(a.Board(), args[0]); cerr != nil || names {
		if cerr != nil {
			return none, cerr
		}
		return runOrderCategories(e, a, args[0], args[1:], o)
	}

	anchor, rerr := resolve(a.Board(), args[0])
	if rerr != nil {
		return none, rerr
	}

	var anchorParentRef string
	if anchor.ParentID != "" {
		anchorParentRef = anchor.ParentID
	}

	moved := make([]*task.Task, 0, len(args)-1)
	for _, ref := range args[1:] {
		t, rerr := resolveOrderTask(a.Board(), ref)
		if rerr != nil {
			return none, rerr
		}
		// A sibling of the anchor is not moved, so it needs no check, and
		// checking would resolve a parent that may be a stub.
		if t.ParentID != anchor.ParentID {
			if cerr := a.CheckMove(t.ID, anchorParentRef); cerr != nil {
				return none, cerr
			}
		}
		moved = append(moved, t)
	}

	ids := idsOf(moved)
	named := append([]string{anchor.ID}, ids...)

	written, werr := a.Order(anchor.ID, ids)
	if readBackFailed(werr) {
		landed := landedOf(moved, written, werr)
		if len(landed) > 0 {
			fmt.Fprintf(e.stdout, "Grouping after %s: %s\n", render.Ref(anchor), strings.Join(refsOf(landed), ", "))
		}
		printPulledBack(e, a.Board(), notChildrenOf(notIn(written, ids), anchor.ParentID), o)
		return render.Summary{Verb: "order", Named: landed, Target: "after " + render.HeaderRef(anchor)}, werr
	}
	if werr != nil {
		// A mid-run failure still leaves the context tree worth drawing: the
		// board a.Board() reads is the one Order reloaded, partial write or
		// not, and what landed — the tasks written and the ancestors pulled
		// back — is marked in it.
		o.Highlight = setOf(idsOf(written))
		fmt.Fprint(e.stdout, render.Context(a.Board(), tasksOf(a.Board(), named, idsOf(written)), o))
		return none, werr
	}

	if written == nil {
		fmt.Fprintf(e.stdout, "Already after %s: %s\n", render.Ref(anchor), strings.Join(refsOf(moved), ", "))
		return none, nil
	}

	fmt.Fprintf(e.stdout, "Grouping after %s: %s\n", render.Ref(anchor), strings.Join(refsOf(moved), ", "))

	o.Highlight = setOf(idsOf(written))
	fmt.Fprint(e.stdout, render.Context(a.Board(), tasksOf(a.Board(), named, idsOf(written)), o))
	return render.Summary{Verb: "order", Named: moved, Target: "after " + render.HeaderRef(anchor)}, nil
}

// namesCategory reports whether ref, the first thing an order names, is a
// category rather than a task: it resolves to no task but does resolve to a
// category. A task ref always wins. A ref that is neither is left to the task
// path to report; an ambiguous category is reported as such.
func namesCategory(b *task.Board, ref string) (bool, error) {
	if _, err := b.Resolve(ref); !errors.Is(err, task.ErrNotFound) {
		return false, nil
	}
	_, err := resolveCategory(b, ref)
	var missing *task.CategoryNotFoundError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &missing):
		return false, nil
	}
	return false, err
}

// resolveOrderTask is resolve for a ref an order takes as a task: a ref that
// is no task but names a category is the mix of tasks and categories order
// refuses, and one matching several categories is that ambiguity, not an
// unknown task.
func resolveOrderTask(b *task.Board, ref string) (*task.Task, error) {
	t, err := resolve(b, ref)
	if err == nil {
		return t, nil
	}
	names, cerr := namesCategory(b, ref)
	if cerr != nil {
		return nil, cerr
	}
	if names {
		return nil, errOrderMix
	}
	return nil, err
}

var errOrderMix = errors.New("tasker: order takes tasks or categories, not both")

// runOrderCategories is runOrder for categories: anchor is empty with --front.
// Every ref must be a category, checked before the first write; a ref that
// names a task counts as a task, and a run mixing the two is refused.
func runOrderCategories(e *env, a *app.App, anchor string, refs []string, o render.Options) (render.Summary, error) {
	if err := checkCategoryRefs(a.Board(), append([]string{anchor}, refs...)); err != nil {
		return render.Summary{}, err
	}

	var written []*task.Category
	var err error
	if anchor == "" {
		written, err = a.OrderCategoriesFront(refs)
	} else {
		written, err = a.OrderCategories(anchor, refs)
	}
	summary := render.Summary{Verb: "order", Words: categoryNames(a.Board(), refs), Target: categoryTarget(a.Board(), anchor)}
	if readBackFailed(err) {
		// What landed cannot be read back, so no list is drawn. A write that
		// failed as well left only the categories written moved: name them.
		switch {
		case !writeFailedToo(err):
			fmt.Fprintln(e.stdout, "Categories reordered")
		case len(written) > 0:
			names := make([]string, len(written))
			for i, c := range written {
				names[i] = c.Name
			}
			fmt.Fprintf(e.stdout, "Categories reordered: %s\n", strings.Join(names, ", "))
		}
		return summary, err
	}
	if err != nil {
		return render.Summary{}, err
	}

	if written == nil {
		fmt.Fprintln(e.stdout, "Categories already in that order")
	} else {
		fmt.Fprintln(e.stdout, "Categories reordered")
	}
	fmt.Fprint(e.stdout, render.Categories(a.Board(), o))
	return summary, nil
}

// categoryTarget is where a category order puts its categories: after the
// anchor, or first when there is none.
func categoryTarget(b *task.Board, anchor string) string {
	if anchor == "" {
		return "first"
	}
	return "after " + categoryNames(b, []string{anchor})[0]
}

// categoryNames is the names of the categories refs resolve to; checkCategoryRefs
// has already shown that every one does.
func categoryNames(b *task.Board, refs []string) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		name := ref
		if c, err := resolveCategory(b, ref); err == nil {
			name = c.Name
		}
		out = append(out, name)
	}
	return out
}

// checkCategoryRefs checks, before the first write, that every ref of a
// category order is a category; an empty ref (the --front anchor) is
// skipped.
func checkCategoryRefs(b *task.Board, refs []string) error {
	for _, ref := range refs {
		if ref == "" {
			continue
		}
		_, err := b.Resolve(ref)
		switch {
		case err == nil:
			return errOrderMix
		case !errors.Is(err, task.ErrNotFound):
			// An ambiguous task prefix is still a task ref (a task wins).
			return task.RefError(ref, err)
		}
		if _, err := resolveCategory(b, ref); err != nil {
			return err
		}
	}
	return nil
}

// refsOf reads refs off a slice of tasks, in order, exactly as a row would
// print them.
func refsOf(ts []*task.Task) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, render.Ref(t))
	}
	return out
}

// runOrderFront is runOrder's --front path: every argument is a moved task,
// the first one's parent is the sibling set the rest are judged and placed
// against, and a.OrderFront carries out exactly the validation and the
// folded one-operation write runOrder's own path does.
func runOrderFront(e *env, a *app.App, args []string, o render.Options) (render.Summary, error) {
	none := render.Summary{}
	moved := make([]*task.Task, 0, len(args))
	for _, ref := range args {
		t, rerr := resolveOrderTask(a.Board(), ref)
		if rerr != nil {
			return none, rerr
		}
		moved = append(moved, t)
	}

	lead := moved[0]
	var leadParentRef string
	if lead.ParentID != "" {
		leadParentRef = lead.ParentID
	}
	for _, t := range moved[1:] {
		// As in orderRun: a sibling of the lead is not moved.
		if t.ParentID == lead.ParentID {
			continue
		}
		if cerr := a.CheckMove(t.ID, leadParentRef); cerr != nil {
			return none, cerr
		}
	}

	ids := idsOf(moved)

	written, werr := a.OrderFront(ids)
	if readBackFailed(werr) {
		landed := landedOf(moved, written, werr)
		if len(landed) > 0 {
			fmt.Fprintf(e.stdout, "Moved to the front: %s\n", strings.Join(refsOf(landed), ", "))
		}
		printPulledBack(e, a.Board(), notChildrenOf(notIn(written, ids), lead.ParentID), o)
		return render.Summary{Verb: "order", Named: landed, Target: "first"}, werr
	}
	if werr != nil {
		o.Highlight = setOf(idsOf(written))
		fmt.Fprint(e.stdout, render.Context(a.Board(), tasksOf(a.Board(), ids, idsOf(written)), o))
		return none, werr
	}

	if written == nil {
		fmt.Fprintf(e.stdout, "Already at the front: %s\n", strings.Join(refsOf(moved), ", "))
		return none, nil
	}

	fmt.Fprintf(e.stdout, "Moved to the front: %s\n", strings.Join(refsOf(moved), ", "))

	o.Highlight = setOf(idsOf(written))
	fmt.Fprint(e.stdout, render.Context(a.Board(), tasksOf(a.Board(), ids, idsOf(written)), o))
	return render.Summary{Verb: "order", Named: moved, Target: "first"}, nil
}

// idsOf reads the ids off a slice of tasks, in order.
func idsOf(ts []*task.Task) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.ID)
	}
	return out
}

// landedOf is the tasks of moved that an order whose board could not be read
// back reports as placed. A failure in the pull-back (app.ErrNotPlaced) comes
// before the first placement: nothing was placed. With only the read-back
// failing after that, all of moved is in place, a task already where it
// belonged included, and whichever tasks the final placement wrote; when a
// write failed as well, only the tasks of moved that were written landed.
func landedOf(moved, written []*task.Task, err error) []*task.Task {
	if errors.Is(err, app.ErrNotPlaced) {
		return nil
	}
	if !writeFailedToo(err) {
		return moved
	}
	wrote := setOf(idsOf(written))
	var out []*task.Task
	for _, t := range moved {
		if wrote[t.ID] {
			out = append(out, t)
		}
	}
	return out
}

// notChildrenOf is ts without the tasks directly under parentID. After an
// order, those are siblings Placement only re-keyed; the ancestors it pulled
// back are the destination parent and the tasks above it, never its children.
func notChildrenOf(ts []*task.Task, parentID string) []*task.Task {
	var out []*task.Task
	for _, t := range ts {
		if t.ParentID != parentID {
			out = append(out, t)
		}
	}
	return out
}

// notIn is ts without the tasks whose ids are in ids.
func notIn(ts []*task.Task, ids []string) []*task.Task {
	skip := setOf(ids)
	var out []*task.Task
	for _, t := range ts {
		if !skip[t.ID] {
			out = append(out, t)
		}
	}
	return out
}
