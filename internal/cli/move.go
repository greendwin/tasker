package cli

import (
	"fmt"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

func newMoveCmd(e *env) *cobra.Command {
	var parentRef string
	var root bool

	cmd := &cobra.Command{
		Use:   "move <ref>... (--parent <ref> | --root)",
		Short: "Reparent a task, or move it to the root",
		Long: "Move one or more tasks under a new parent, or out to the root, and\n" +
			"print the run in context.\n\n" +
			"Each <ref> is an alias, a task id, or an unambiguous id prefix. Moving a\n" +
			"task carries its own subtasks with it, so the new parent must leave room\n" +
			"for the deepest one: tasks nest three levels deep at most. A task moved\n" +
			"out from under a story loses the category only a root story may carry.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMove(e, args, parentRef, root)
		},
	}

	cmd.Flags().StringVarP(&parentRef, "parent", "p", "", "new parent to move the task(s) under")
	cmd.Flags().BoolVar(&root, "root", false, "move the task(s) to the root")

	return cmd
}

// runMove is the body of `tasker move`, following runStatus's shape: every
// reference — the tasks named and the destination — is resolved and checked
// before the first write, so a refusal over one of them leaves the whole run
// unwritten, then each task is moved in turn and drawn in one context tree.
func runMove(e *env, refs []string, parentRef string, root bool) (err error) {
	if (parentRef != "") == root {
		return fmt.Errorf("tasker: give exactly one of --parent or --root")
	}

	a, err := app.Open(e.dir)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	var parentID string
	if parentRef != "" {
		parent, rerr := resolve(a.Board(), parentRef)
		if rerr != nil {
			return rerr
		}
		parentID = parent.ID
	}

	o := render.Options{Color: e.color()}

	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		t, rerr := resolve(a.Board(), ref)
		if rerr != nil {
			return rerr
		}
		if cerr := a.CheckMove(t.ID, parentID); cerr != nil {
			return cerr
		}
		ids = append(ids, t.ID)
	}

	var named, changed []string
	var writeErr error
	for _, id := range ids {
		before := a.Board().Tasks[id]
		verb := moveVerb(a.Board(), before, parentID, root)

		moved, merr := a.Move(id, parentID)
		if merr != nil {
			writeErr = merr
			break
		}
		if moved {
			changed = append(changed, id)
		}
		named = append(named, id)
		fmt.Fprint(e.stdout, render.Headline(before, verb, o))
	}

	if len(named) > 0 {
		o.Highlight = setOf(changed)
		fmt.Fprint(e.stdout, render.Context(a.Board(), tasksOf(a.Board(), named, changed), o))
	}
	return writeErr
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
	return "moved under " + displayRef(b.Tasks[parentID])
}

// displayRef is a task's ref exactly as a row would print it: its alias, or
// the first seven characters of its id when it has none.
func displayRef(t *task.Task) string {
	if t.Alias != "" {
		return t.Alias
	}
	if len(t.ID) > 7 {
		return t.ID[:7]
	}
	return t.ID
}
