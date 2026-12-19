package tui

import "github.com/greendwin/tasker/internal/render"

// allShowsEverything is what a says while A is on: per-story choices would
// change nothing on screen.
const allShowsEverything = "A shows everything; press A to go back"

// recordKept adds every open task the tree draws to kept, so a task that had
// a row while open keeps it once it closes, for the rest of the session.
func (m *Model) recordKept() {
	b := m.src.Board()
	for _, l := range m.lines {
		if t := b.Tasks[l.TaskID]; t != nil && !t.Status.Closed() {
			m.kept[t.ID] = true
		}
	}
}

// toggleShown is a: on a task row it toggles the closed tasks of the row's
// story; on a header it shows every story of the category, or hides them all
// when every one is shown already.
func (m *Model) toggleShown(l render.Line) {
	if m.all {
		m.setStatus(allShowsEverything, false)
		return
	}
	b := m.src.Board()
	if l.TaskID != "" {
		s := render.StoryOf(b, l.TaskID)
		if m.shown[s] {
			delete(m.shown, s)
		} else {
			m.shown[s] = true
		}
		m.rebuild()
		return
	}
	var stories []string
	every := true
	for _, r := range b.Roots {
		if m.rootCat(r.ID) == l.Cat {
			stories = append(stories, r.ID)
			every = every && m.shown[r.ID]
		}
	}
	for _, s := range stories {
		if every {
			delete(m.shown, s)
		} else {
			m.shown[s] = true
		}
	}
	m.rebuild()
}

// toggleAll is A, list --all; turning it off also drops every per-story
// choice.
func (m *Model) toggleAll() {
	m.all = !m.all
	if !m.all {
		clear(m.shown)
	}
	m.rebuild()
}
