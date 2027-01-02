package tui

import (
	"maps"

	"github.com/greendwin/tasker/internal/render"
)

// allShowsEverything is what a says while A is on: per-story choices would
// change nothing on screen.
const allShowsEverything = "A shows everything; press A to go back"

// recordKept adds every open task to kept, one that a fold or a filter hides
// too, so that a task that was open in this session keeps its row once it
// closes, until closed tasks are hidden.
func (m *Model) recordKept() {
	for id, t := range m.src.Board().Tasks {
		if !t.Status.Closed() {
			m.kept[id] = true
		}
	}
}

// toggleShown is a: on a task row it shows the closed tasks of the row's
// story, on a header those of every story in the category. When all of them
// are on screen already it hides them, those kept since they closed too.
func (m *Model) toggleShown(l render.Line) {
	if m.all {
		m.setStatus(allShowsEverything, false)
		return
	}
	b := m.src.Board()
	stories := map[string]bool{}
	if l.TaskID != "" {
		stories[render.StoryOf(b, l.TaskID)] = true
	} else {
		for _, r := range b.Roots {
			if m.rootCat(r.ID) == l.Cat {
				stories[r.ID] = true
			}
		}
	}

	var closed []string
	hidden := false
	for id, t := range b.Tasks {
		if s := render.StoryOf(b, id); t.Status.Closed() && stories[s] {
			closed = append(closed, id)
			// kept has tasks too that were never on screen.
			hidden = hidden || !m.shown[s] && !(m.kept[id] && m.lineOf(id) >= 0)
		}
	}
	for s := range stories {
		if hidden {
			m.shown[s] = true
		} else {
			delete(m.shown, s)
		}
	}
	if !hidden {
		for _, id := range closed {
			delete(m.kept, id)
		}
	}
	m.rebuild()
}

// toggleAll is A, list --all; turning it off hides every closed task: it
// drops the per-story choices and what was kept.
func (m *Model) toggleAll() {
	m.all = !m.all
	if !m.all {
		clear(m.shown)
		m.dropClosed()
	}
	m.rebuild()
}

// closedKept reports whether task id, one of kept, is closed or gone by now.
func (m *Model) closedKept(id string) bool {
	t := m.src.Board().Tasks[id]
	return t == nil || t.Status.Closed()
}

// dropClosed forgets the closed tasks that were kept; the next rebuild hides
// them, but for those that a or A shows.
func (m *Model) dropClosed() {
	maps.DeleteFunc(m.kept, func(id string, _ bool) bool { return m.closedKept(id) })
}

// noteClosed records the closed tasks that the sync about to start hides.
func (m *Model) noteClosed() {
	m.sync.hides = nil
	for id := range m.kept {
		if m.closedKept(id) {
			m.sync.hides = append(m.sync.hides, id)
		}
	}
}

// hideSynced hides what noteClosed recorded once the sync has ended. An edit,
// a prompt or a move that is open may be about one of them, so it waits for
// normal mode.
func (m *Model) hideSynced() {
	if m.sync.running || m.sync.hides == nil || m.mode != modeNormal {
		return
	}
	for _, id := range m.sync.hides {
		if m.closedKept(id) {
			delete(m.kept, id)
		}
	}
	m.sync.hides = nil
	m.rebuild()
}
