package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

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
	Missing []string     // the old ids of .tasker/ no task carries, in file order; only when Already
	Rows    []TaskerRow  // every task carrying t:from:, in board tree order
	Open    int          // rows whose task is open
	Stories []*task.Task // open imported roots with no category; nil when Already

	// PulledBack is the imported tasks the heal moved back because they
	// were recorded ahead of their subtasks, as they stand after the heal,
	// in board tree order; nil when Already.
	PulledBack []*task.Task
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
//
// When a write fails partway the import takes its earlier writes back, and
// this App is not to be read afterwards. They stay when another process wrote
// meanwhile, or when the process was killed: a rerun then lists in Missing the
// old ids it finds no task for. A task added to .tasker/, renumbered there or
// deleted from the board since a complete import is listed the same.
func (a *App) ImportTasker(root string) (TaskerResult, error) {
	tree, err := dottasker.Read(root)
	if err != nil || !tree.Found {
		return TaskerResult{}, err
	}

	for _, t := range a.readableTasks() {
		if t.From != "" {
			res := a.taskerRows()
			res.Already = true
			res.Missing = missingFrom(tree, res.Rows)
			return res, nil
		}
	}

	var problems []string
	for _, r := range tree.Roots {
		r.Walk(func(t *dottasker.Task, _ int) {
			if _, err := checkTitle(t.Title); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %s: %s", t.Path, t.ID, problemText(err)))
			}
			if _, err := checkDescription(t.Description); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %s: %s", t.Path, t.ID, problemText(err)))
			}
		})
	}
	if len(problems) > 0 {
		return TaskerResult{}, &dottasker.ProblemsError{Problems: problems}
	}

	// The identity the writes need is made first and kept, so that taking the
	// import back never leaves the config naming one the board lacks.
	if _, err := a.repo.Identity(); err != nil {
		return TaskerResult{}, err
	}
	mark := a.repo.Mark()
	res, err := a.writeTaskerTree(tree)
	if err == nil {
		return res, nil
	}
	undone, uerr := a.repo.TakeBack(mark)
	if undone {
		return TaskerResult{}, fmt.Errorf("%w\nThe .tasker/ import was undone: nothing was imported.", err)
	}
	if a.repo.Mark() == mark {
		return TaskerResult{}, err // it failed before its first write
	}
	return TaskerResult{}, fmt.Errorf("%w\n.tasker/ is partly imported; tasker upgrade lists what is missing.", errors.Join(err, uerr))
}

// missingFrom is the old ids of tree no row carries, in tree order.
func missingFrom(tree dottasker.Tree, rows []TaskerRow) []string {
	have := map[string]bool{}
	for _, r := range rows {
		have[r.OldID] = true
	}
	var missing []string
	for _, r := range tree.Roots {
		r.Walk(func(t *dottasker.Task, _ int) {
			if !have[t.ID] {
				missing = append(missing, t.ID)
			}
		})
	}
	return missing
}

// writeTaskerTree makes ImportTasker's writes: every task of tree, then the
// heal and the todo labels it calls for.
func (a *App) writeTaskerTree(tree dottasker.Tree) (TaskerResult, error) {
	todo := map[string]bool{}
	for _, id := range tree.Todo {
		todo[id] = true
	}
	var last string
	for i, r := range tree.Roots {
		if i == 0 {
			last = ordAfter(a.board, nil)
		} else {
			last = task.KeyAfter(last)
		}
		if err := a.importTaskerTask(r, "", last, todo); err != nil {
			return TaskerResult{}, err
		}
	}

	if err := a.reloadAfterWrite(); err != nil {
		return TaskerResult{}, err
	}
	// The board already reads a parent ahead of its work as pulled back, so
	// the recorded status comes from the tree, not from the board.
	recorded := map[string]task.Status{}
	for _, r := range tree.Roots {
		r.Walk(func(t *dottasker.Task, _ int) {
			recorded[t.ID] = importedStatus(t)
		})
	}
	if _, err := a.healFolded(); err != nil {
		return TaskerResult{}, err
	}
	// todo was written only on tasks recorded open; one the heal pulled back
	// is open now, so it gets todo too.
	wrote := false
	for _, t := range a.readableTasks() {
		if t.From != "" && todo[t.From] && !t.Status.Closed() && !slices.Contains(t.Labels, task.TodoLabel) {
			if err := a.repo.SetLabels(t.ID, []string{task.TodoLabel}, nil); err != nil {
				return TaskerResult{}, err
			}
			wrote = true
		}
	}
	if wrote {
		if err := a.reloadAfterWrite(); err != nil {
			return TaskerResult{}, err
		}
	}

	res := a.taskerRows()
	for _, r := range res.Rows {
		if was, ok := recorded[r.OldID]; ok && was != r.Task.Status {
			res.PulledBack = append(res.PulledBack, r.Task)
		}
	}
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
	status := importedStatus(t)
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

// problemText words a title or description error for an import problem line:
// the CLI errors carry the "tasker: " prefix and name the --desc flag, which
// mean nothing for a line of a .tasker/ file.
func problemText(err error) string {
	switch {
	case errors.Is(err, ErrEmptyTitle):
		return "title cannot be empty"
	case errors.Is(err, ErrMultilineTitle):
		return "title must be a single line"
	case errors.Is(err, ErrUnsafeTitle):
		return "title must be printable text"
	case errors.Is(err, ErrUnsafeDescription):
		return "description must be printable text"
	}
	return strings.TrimPrefix(err.Error(), "tasker: ")
}

// importedStatus is the status a task is written with: as recorded, except
// that a task still open under archive/ lands cancelled.
func importedStatus(t *dottasker.Task) task.Status {
	if t.Archived && !t.Status.Closed() {
		return task.StatusCancelled
	}
	return t.Status
}
