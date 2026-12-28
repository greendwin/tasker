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
		b := m.src.Board()
		maps.DeleteFunc(m.kept, func(id string, _ bool) bool {
			t := b.Tasks[id]
			return t == nil || t.Status.Closed()
		})
	}
	m.rebuild()
}
