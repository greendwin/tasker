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

func newMoveCmd(e *env) *cobra.Command {
	var dest moveDest

	cmd := &cobra.Command{
		Use:   "move <ref>... (--parent <ref> | --root | --cat <cat> | --no-cat | --delete)",
		Short: "Reparent a task, move it to the root, or file it in a category",
		Long: "Move one or more tasks under a new parent, out to the root, or into a\n" +
			"category, and print the run in context.\n\n" +
			"Each <ref> is an alias, a task id, an unambiguous id prefix, or alias/id\n" +
			"as view prints it. Give exactly one destination: --parent, --root, --cat\n" +
			"or --no-cat. Moving a task carries its own subtasks with it, and a task\n" +
			"cannot move beneath itself. A task moved out to the root takes the\n" +
			"category of the story it came from; --cat makes it a root story in the\n" +
			"given category and --no-cat a root story with none.\n\n" +
			"--delete removes a task created by accident from this clone, for good; a\n" +
			"task with subtasks needs --force, which removes them too. It is refused\n" +
			"for a task a remote already holds: cancel that one instead. There is no\n" +
			"delete in the TUI. A remote is known to hold a task once a fetch or push\n" +
			"has recorded its tracking ref, so a task pushed by a plain `git push` and\n" +
			"never fetched back can still be deleted here.",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: e.completeRefs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMove(e, args, dest)
		},
	}

	cmd.Flags().StringVarP(&dest.parentRef, "parent", "p", "", "new parent to move the task(s) under")
	cmd.Flags().BoolVar(&dest.root, "root", false, "move the task(s) to the root")
	cmd.Flags().StringVar(&dest.catRef, "cat", "", "category to make the task(s) root stories in")
	cmd.Flags().BoolVar(&dest.noCat, "no-cat", false, "make the task(s) root stories with no category")
	cmd.Flags().BoolVar(&dest.delete, "delete", false, "remove the task(s) from this clone, if not yet pushed")
	cmd.Flags().BoolVar(&dest.force, "force", false, "with --delete, remove the subtasks too")
	completeFlag(cmd, "parent", e.completeParent(true))
	completeFlag(cmd, "cat", e.completeCategories)

	return cmd
}

// moveDest is where a move goes; exactly one field is set.
// delete counts as one: it is where the task goes. force only goes with it.
type moveDest struct {
	parentRef, catRef   string
	root, noCat, delete bool
	force               bool
}

func (d moveDest) count() int {
	n := 0
	for _, set := range []bool{d.parentRef != "", d.catRef != "", d.root, d.noCat, d.delete} {
		if set {
			n++
		}
	}
	return n
}

// runMove is the body of `tasker move`, following runStatus's shape: every
// reference — the tasks named and the destination — is resolved and checked
// before the first write, so a refusal over one of them leaves the whole run
// unwritten, then each task is moved in turn and drawn in one context tree.
func runMove(e *env, refs []string, dest moveDest) (err error) {
	if dest.count() != 1 {
		return errors.New("tasker: give exactly one of --parent, --root, --cat, --no-cat or --delete")
	}
	if dest.force && !dest.delete {
		return errors.New("tasker: --force goes with --delete")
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
		if dest.delete {
			return runDelete(e, a, refs, dest.force)
		}
		return moveRun(e, a, refs, dest)
	})
}

// moveRun is runMove inside its command, for a destination that is not
// --delete.
func moveRun(e *env, a *app.App, refs []string, dest moveDest) (render.Summary, error) {
	none := render.Summary{}
	// --parent names a task, or else a category: a category destination is
	// the same move as --cat.
	var resolvedParent string
	if dest.parentRef != "" {
		id, rerr := parentOrCategory(a.Board(), dest.parentRef)
		if rerr != nil {
			return none, rerr
		}
		if a.Board().Tasks[id] == nil {
			dest.parentRef, dest.catRef = "", id
		} else {
			resolvedParent = id
		}
	}

	// check, move and verb are the destination's three parts: the pre-write
	// refusal for one task, the write, and the headline word for it.
	var check func(id string) error
	var move func(id string) (bool, []*task.Task, error)
	var verb func(before *task.Task, moved bool) string
	// target is how the commit message says where the tasks went.
	var target string

	if dest.catRef != "" || dest.noCat {
		catID, catName := "", ""
		if dest.catRef != "" {
			c, rerr := resolveCategory(a.Board(), dest.catRef)
			if rerr != nil {
				return none, rerr
			}
			catID, catName = c.ID, c.Name
		}
		target = "to no category"
		if catID != "" {
			target = "to " + catName
		}
		check = func(string) error { return nil }
		move = func(id string) (bool, []*task.Task, error) {
			moved, err := a.MoveToCategory(id, catID)
			return moved, nil, err
		}
		verb = func(_ *task.Task, moved bool) string {
			switch {
			case !moved:
				return "was already there"
			case catID == "":
				return "moved out of its category"
			}
			return "moved to " + catName
		}
	} else {
		var parentID string
		if dest.parentRef != "" {
			parentID = resolvedParent
			target = "under " + render.HeaderRef(a.Board().Tasks[parentID])
		} else {
			target = "root"
		}
		check = func(id string) error { return a.CheckMove(id, parentID) }
		move = func(id string) (bool, []*task.Task, error) { return a.Move(id, parentID) }
		verb = func(before *task.Task, _ bool) string {
			return moveVerb(a.Board(), before, parentID, dest.root)
		}
	}

	o := render.Options{Color: e.color()}

	// A task named twice moves once. typed is each id's ref as the user gave
	// it, in step with ids.
	ids := make([]string, 0, len(refs))
	typed := make([]string, 0, len(refs))
	for _, ref := range refs {
		t, rerr := resolve(a.Board(), ref)
		if rerr != nil {
			return none, rerr
		}
		if cerr := check(t.ID); cerr != nil {
			return none, cerr
		}
		if slices.Contains(ids, t.ID) {
			continue
		}
		ids = append(ids, t.ID)
		typed = append(typed, ref)
	}

	var named, changed []string
	var namedTasks, pulledBack []*task.Task
	var writeErr error
	var lines []headline
	for i, id := range ids {
		// untried names what a break leaves unreached, as the user typed it.
		untried := func(err error) error {
			if i+1 >= len(typed) {
				return err
			}
			return fmt.Errorf("%w\nnot tried: %s", err, strings.Join(typed[i+1:], ", "))
		}
		// before is the task as it stood ahead of the write; the write reloads
		// the board but leaves this value as it was.
		before := a.Board().Tasks[id]

		moved, pulled, merr := move(id)
		pulledBack = append(pulledBack, pulled...)
		if merr != nil && !moved {
			// The ancestors pulled back before the failure stay pulled back,
			// and are drawn marked; the task itself did not move.
			changed = append(changed, idsOf(pulled)...)
			writeErr = untried(merr)
			break
		}
		// moved with merr set is a move that landed and only the read-back
		// failed: it is reported before the error is (p0).
		if moved {
			changed = append(changed, id)
			changed = append(changed, idsOf(pulled)...)
		}
		named = append(named, id)
		namedTasks = append(namedTasks, before)
		lines = append(lines, headline{render.Headline(a.Board(), before, verb(before, moved), o), moved})
		if merr != nil {
			writeErr = untried(merr)
			break
		}
	}

	printed := printHeadlines(e, lines, writeErr)
	if readBackFailed(writeErr) {
		printPulledBack(e, a.Board(), pulledBack, o)
	} else if len(named)+len(changed) > 0 {
		o.Highlight = setOf(changed)
		printTree(e, a.Board(), tasksOf(a.Board(), named, changed), printed, o)
	}
	summary := render.Summary{Verb: "move", Named: dedupe(namedTasks), Target: target}
	if pulled := dedupe(pulledBack); len(pulled) > 0 {
		summary.Also = []render.SummaryGroup{{Label: "pulled back", Tasks: pulled}}
	}
	return summary, writeErr
}

// runDelete is `tasker move --delete`: every reference is checked before the
// first removal, then each task is removed in turn. A task already removed
// with a forced parent earlier in the run is skipped. Each named task gets a
// "deleted" headline, and the parents left behind are drawn in context, unless
// the board could not be read back after the removal. A run that fails
// part-way also reports every other task it removed before then.
func runDelete(e *env, a *app.App, refs []string, force bool) (render.Summary, error) {
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		t, err := resolve(a.Board(), ref)
		if err != nil {
			return render.Summary{}, err
		}
		if err := a.CheckDelete(t.ID, force); err != nil {
			return render.Summary{}, err
		}
		ids = append(ids, t.ID)
	}

	o := render.Options{Color: e.color()}
	// named holds each named task as it was before the first write: a task
	// removed along with a parent named before it is gone from the board by
	// the time its turn comes, and is still reported.
	named := make([]*task.Task, len(ids))
	for i, id := range ids {
		named[i] = a.Board().Tasks[id]
	}
	gone := map[string]bool{}
	// removed is every task gone, in removal order, as it was before.
	var removed []*task.Task
	reported := map[string]bool{}
	headline := func(t *task.Task) {
		if gone[t.ID] && !reported[t.ID] {
			reported[t.ID] = true
			fmt.Fprint(e.stdout, render.Headline(a.Board(), t, "deleted", o))
		}
	}
	// report names the named tasks that went. A run that failed part-way
	// also names every other task it removed — the subtasks of a story whose
	// own removal failed are gone, and nothing else would say so.
	report := func(failed bool) {
		for _, t := range named {
			headline(t)
		}
		if failed {
			for _, t := range removed {
				headline(t)
			}
		}
	}

	var parents []string
	var writeErr error
	for _, t := range named {
		if gone[t.ID] {
			continue
		}
		went, err := a.Delete(t.ID, force)
		for _, r := range went {
			gone[r.ID] = true
			removed = append(removed, r)
		}
		if t.ParentID != "" && gone[t.ID] {
			parents = append(parents, t.ParentID)
		}
		if err != nil {
			// The named task that failed to go may have lost some of its
			// subtasks: draw it with what is left.
			if !gone[t.ID] {
				parents = append(parents, t.ID)
			}
			writeErr = err
			break
		}
	}
	report(writeErr != nil)

	// A board that could not be read back still holds the removed tasks:
	// the headlines stand alone.
	if left := tasksOf(a.Board(), parents); len(left) > 0 && !readBackFailed(writeErr) {
		fmt.Fprint(e.stdout, render.Context(a.Board(), left, o))
	}
	// The removed subtasks are listed apart from the tasks the user named.
	namedIDs := setOf(idsOf(named))
	var subtasks []*task.Task
	for _, t := range removed {
		if !namedIDs[t.ID] {
			subtasks = append(subtasks, t)
		}
	}
	summary := render.Summary{Verb: "delete", Named: dedupe(named)}
	if len(subtasks) > 0 {
		summary.Also = []render.SummaryGroup{{Label: "removed", Tasks: subtasks}}
	}
	return summary, writeErr
}

// moveVerb is the word a move's headline reads with: the task's own report of
// what happened, named the way `tasker status` names its own action words.
func moveVerb(b *task.Board, t *task.Task, parentID string, root bool) string {
	if t.ParentID == parentID {
		return "was already there"
	}
	if root {
		return "moved to root"
	}
	return "moved under " + render.Ref(b.Tasks[parentID])
}
