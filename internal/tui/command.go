package tui

import (
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// command runs one user action as one source Command, so that all its source
// calls, checks included, see the healed board and land in one commit. What it
// wrote is the next step to undo, a failure's writes too, so fn gives its
// summary on failure as well.
func (m *Model) command(fn func() (render.Summary, error)) error {
	warning, err := m.commandQuietly(fn)
	m.showWarning(warning, err)
	return err
}

// commandQuietly is command that hands the warning back instead of showing it,
// for work that ends without a key press (see report).
func (m *Model) commandQuietly(fn func() (render.Summary, error)) (warning string, err error) {
	warning, err = m.src.Command(fn)
	m.sync.wrote = true
	if step := m.src.LastStep(); len(step.Commits) > 0 {
		m.undos, m.redos = append(m.undos, undoStep{Step: step}), nil
		m.commented = false
	}
	return warning, err
}

// run is command without the step to undo. A warning with no error shows in
// the status bar; callers show an error after it, which wins. Update then
// counts what is unsynced again.
func (m *Model) run(fn func() (render.Summary, error)) error {
	warning, err := m.src.Command(fn)
	m.sync.wrote = true
	m.showWarning(warning, err)
	return err
}

func (m *Model) showWarning(warning string, err error) {
	if err == nil && warning != "" {
		m.setStatus(oneLine(warning), true)
	}
}

// statusWords are a status command's CLI name and the word its summary
// labels the tasks it changed on the side with ("also finished").
var statusWords = map[task.Status]struct{ verb, changed string }{
	task.StatusInProgress: {"start", "started"},
	task.StatusInReview:   {"review", "marked for review"},
	task.StatusPending:    {"reset", "reset to pending"},
	task.StatusDone:       {"done", "finished"},
	task.StatusCancelled:  {"cancel", "cancelled"},
}

// tasksByID reads ids off the board as it stands now.
func (m *Model) tasksByID(ids []string) []*task.Task {
	b := m.src.Board()
	out := make([]*task.Task, 0, len(ids))
	for _, id := range ids {
		if t := b.Tasks[id]; t != nil {
			out = append(out, t)
		}
	}
	return out
}

// moveTarget is how a summary says where tasks went for a parent ref as
// typed: "under alias/id" when it names a task, "to <category>" when it names
// a category, "root" when it is empty.
func (m *Model) moveTarget(parentRef string) string {
	if parentRef == "" {
		return "root"
	}
	b := m.src.Board()
	if p, err := b.Resolve(parentRef); err == nil {
		return "under " + render.HeaderRef(p)
	}
	if c, err := b.ResolveCategory(parentRef); err == nil {
		return "to " + c.Name
	}
	return "under " + parentRef
}

// categoryName is the name of the category ref names, or ref when it names
// none.
func (m *Model) categoryName(ref string) string {
	if c, err := m.src.Board().ResolveCategory(ref); err == nil {
		return c.Name
	}
	return ref
}

// notNamed is the tasks of written whose id is not in ids, in order.
func notNamed(written []*task.Task, ids []string) []*task.Task {
	named := make(map[string]bool, len(ids))
	for _, id := range ids {
		named[id] = true
	}
	var out []*task.Task
	for _, t := range written {
		if !named[t.ID] {
			out = append(out, t)
		}
	}
	return out
}

// dedupe is ts without a task already listed, by id.
func dedupe(ts []*task.Task) []*task.Task {
	seen := make(map[string]bool, len(ts))
	var out []*task.Task
	for _, t := range ts {
		if !seen[t.ID] {
			seen[t.ID] = true
			out = append(out, t)
		}
	}
	return out
}
