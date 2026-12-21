package app

import (
	"fmt"

	"github.com/greendwin/tasker/internal/dottasker"
	"github.com/greendwin/tasker/internal/task"
)

// TaskerRow is one imported task as the upgrade table prints it.
type TaskerRow struct {
	OldID string
	Task  *task.Task // read off the board after the writes and the heal
	Depth int        // number of ancestors on the board
}

// TaskerResult is what ImportTasker did, read off the board after its
// writes.
type TaskerResult struct {
	Found   bool         // .tasker/ exists
	Already bool         // the board already held imported tasks; nothing was written
	Rows    []TaskerRow  // every task carrying t:from:, in board tree order
	Open    int          // rows whose task is open
	Stories []*task.Task // open imported roots with no category; nil when Already
}

// ImportTasker imports root's mcp-tasker .tasker/ tree onto the board. Call
// it inside Command: its writes are meant to be one commit.
//
// Every old task is written straight to the repository with its final
// parent, order key, status and a t:from:<old id> label, parents first. It
// does not go through Create, whose rules would rewrite statuses one task
// at a time; statuses are written as recorded, except that a task still
// open under archive/ lands cancelled. Imported roots go after the board's
// existing roots, and the open tasks .tasker/.todo lists get the todo label.
// A heal folded into the command's commit then gives the open tasks their
// aliases and pulls back any parent recorded ahead of its work: the board's
// rule that a task is never ahead of its children wins over the record.
//
// Rerun detection is board-wide: when any task already carries t:from:,
// nothing is written and the result only lists those tasks. mcp-tasker
// renumbers ids on move, so matching task by task would import a moved task
// twice. Every title and description is checked before anything is
// written; the failures come back together as one *dottasker.ProblemsError.
func (a *App) ImportTasker(root string) (TaskerResult, error) {
	tree, err := dottasker.Read(root)
	if err != nil || !tree.Found {
		return TaskerResult{}, err
	}

	for _, t := range a.readableTasks() {
		if t.From != "" {
			res := a.taskerRows()
			res.Already = true
			return res, nil
		}
	}

	var problems []string
	for _, r := range tree.Roots {
		r.Walk(func(t *dottasker.Task, _ int) {
			if _, err := checkTitle(t.Title); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %s: %v", t.Path, t.ID, err))
			}
			if _, err := checkDescription(t.Description); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %s: %v", t.Path, t.ID, err))
			}
		})
	}
	if len(problems) > 0 {
		return TaskerResult{}, &dottasker.ProblemsError{Problems: problems}
	}

	todo := map[string]bool{}
	for _, id := range tree.Todo {
		todo[id] = true
	}
	last := ""
	for _, r := range a.board.Roots {
		last = max(last, r.Ord)
	}
	for _, r := range tree.Roots {
		last = task.KeyAfter(last)
		if err := a.importTaskerTask(r, "", last, todo); err != nil {
			return TaskerResult{}, err
		}
	}

	if err := a.reloadAfterWrite(); err != nil {
		return TaskerResult{}, err
	}
	if _, err := a.healFolded(); err != nil {
		return TaskerResult{}, err
	}

	res := a.taskerRows()
	for _, r := range a.board.Roots {
		if r.From != "" && !r.Status.Closed() && r.CatID == "" {
			res.Stories = append(res.Stories, r)
		}
	}
	return res, nil
}

// importTaskerTask writes t under parentID with order key ord, then its
// children, each with its new id as their parent. An open task .todo lists
// gets the todo label in the same write.
func (a *App) importTaskerTask(t *dottasker.Task, parentID, ord string, todo map[string]bool) error {
	status := t.Status
	if t.Archived && !status.Closed() {
		status = task.StatusCancelled
	}
	closed, statusLabel := task.StatusLabel(status)

	labels := []string{task.OrdPrefix + ord}
	if parentID != "" {
		labels = append(labels, task.ParentPrefix+parentID)
	}
	if statusLabel != "" {
		labels = append(labels, task.StatusPrefix+statusLabel)
	}
	labels = append(labels, task.FromPrefix+t.ID)
	if !closed && todo[t.ID] {
		labels = append(labels, task.TodoLabel)
	}

	// Checked before any write; this is the title as it is stored, trimmed.
	title, _ := checkTitle(t.Title)
	var id string
	err := a.place("", func() error {
		var cerr error
		id, cerr = a.repo.Create(title, t.Description, labels)
		return cerr
	})
	if err != nil {
		return err
	}
	if closed {
		if err := a.repo.SetClosed(id, true); err != nil {
			return err
		}
	}

	keys := task.SpreadKeys(len(t.Children))
	for i, c := range t.Children {
		if err := a.importTaskerTask(c, id, keys[i], todo); err != nil {
			return err
		}
	}
	return nil
}

// taskerRows is every task on the board carrying t:from:, in tree order,
// with the count of the open ones.
func (a *App) taskerRows() TaskerResult {
	res := TaskerResult{Found: true}
	for _, t := range a.readableTasks() {
		if t.From == "" {
			continue
		}
		res.Rows = append(res.Rows, TaskerRow{OldID: t.From, Task: t, Depth: a.board.Depth(t.ID) - 1})
		if !t.Status.Closed() {
			res.Open++
		}
	}
	return res
}
