package tui

import (
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// command runs one user action as one source Command, so that all its source
// calls, checks included, see the healed board and land in one commit. A
// warning with no error shows in the status bar; callers show an error after
// it, which wins.
func (m *Model) command(fn func() (render.Summary, error)) error {
	warning, err := m.src.Command(fn)
	if err == nil && warning != "" {
		m.setStatus(oneLine(warning), true)
	}
	return err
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

// underTarget is how a summary says where tasks went for a parent ref as
// typed: "under alias/id" when it names a task, "root" when it is empty.
func (m *Model) underTarget(parentRef string) string {
	if parentRef == "" {
		return "root"
	}
	if p, err := m.src.Board().Resolve(parentRef); err == nil {
		return "under " + render.HeaderRef(p)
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
