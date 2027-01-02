package tui

import (
	"maps"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// noMatch is what a tree a filter left empty says.
const noMatch = "No tasks match"

// filterOpensFolds is what h and l say while a filter is on: a fold set then
// would show only once the filter is cleared.
const filterOpensFolds = "the filter shows every category open"

// filterView is the part of the board F2, F3 or F4 narrows the tree to.
type filterView int

const (
	viewAll    filterView = iota
	viewActive            // in progress or in review
	viewTodo
	viewReview
)

// filter narrows the tree to the tasks that match both its text and its view.
type filter struct {
	text string
	view filterView
	// kept holds the tasks that matched, or were created, since the filter
	// last changed: they stay when they stop matching.
	kept map[string]bool
	// home is where the cursor was when the filter went on.
	home place
}

// place is a line and how far down the pane it is drawn.
type place struct {
	key lineKey
	row int
}

func (f filter) on() bool { return f.view != viewAll || strings.TrimSpace(f.text) != "" }

// filterNameWidth is the most the badge gives to a filter's name.
const filterNameWidth = 30

// marker is the word for the filter's kind: its view's, or FILTER for a text alone.
func (f filter) marker() string {
	switch f.view {
	case viewActive:
		return "ACTIVE"
	case viewTodo:
		return "TODO"
	case viewReview:
		return "REVIEW"
	}
	return "FILTER"
}

// name is the filter as the badge shows it: the marker and the text.
func (f filter) name() string {
	name := strings.TrimSpace(f.marker() + " " + strings.TrimSpace(f.text))
	return ansi.Truncate(name, filterNameWidth, "…")
}

// filterMatch is the test the tree is narrowed with, nil while no filter is on.
func (m *Model) filterMatch() func(*task.Task) bool {
	if !m.filter.on() {
		return nil
	}
	match, kept := m.filter.match(m.src.Board()), m.filter.kept
	return func(t *task.Task) bool { return kept[t.ID] || match(t) }
}

// match is f's text and view as a test of a task, without what it kept.
func (f filter) match(b *task.Board) func(*task.Task) bool {
	q := task.Query{Text: f.text, All: true}
	switch f.view {
	case viewActive:
		q.Statuses = []task.Status{task.StatusInProgress, task.StatusInReview}
	case viewReview:
		q.Statuses = []task.Status{task.StatusInReview}
	}
	match := q.Matcher(b)
	if f.view == viewTodo {
		todo := render.HasTodo("")
		return func(t *task.Task) bool { return todo(t) && match(t) }
	}
	return match
}

// recordMatches keeps the drawn matches in the tree until the filter changes.
func (m *Model) recordMatches() {
	if !m.filter.on() {
		return
	}
	for _, l := range m.lines {
		if l.TaskID != "" && !l.Dim {
			m.keepInFilter(l.TaskID)
		}
	}
}

// keepInFilter shows task id until the filter changes, whether it matches or not.
func (m *Model) keepInFilter(id string) {
	if m.filter.kept == nil {
		m.filter.kept = map[string]bool{}
	}
	m.filter.kept[id] = true
}

// toggleView narrows the tree to v, or ends v when it is on. A view opens at
// the place it was left at, else on the cursor's row, else on the first match.
// One that ends keeps the cursor on its row, in the middle of the pane. Tasks
// that closed while they were watched are hidden.
func (m *Model) toggleView(v filterView) {
	m.leaveView()
	m.dropClosed()
	if m.filter.view == v {
		m.applyFilter(filter{text: m.filter.text, home: m.homePlace()}, m.foundPlace(), m.homePlace())
		return
	}
	at := m.cursorPlace()
	want := []place{at}
	if p, ok := m.places[v]; ok {
		want = []place{p, at}
	}
	if !m.applyFilter(filter{text: m.filter.text, view: v, home: m.homePlace()}, want...) {
		m.toFirstMatch()
	}
}

// clearFilter ends the filter and keeps the cursor on its row. Without one it
// goes back to where the cursor was before the filter. It hides closed tasks
// as toggleView does.
func (m *Model) clearFilter() {
	m.leaveView()
	m.dropClosed()
	m.applyFilter(filter{}, m.foundPlace(), m.homePlace())
}

// leaveView notes the cursor's place in the view that is on.
func (m *Model) leaveView() {
	if m.filter.view == viewAll || len(m.lines) == 0 {
		return
	}
	if m.places == nil {
		m.places = map[filterView]place{}
	}
	m.places[m.filter.view] = m.cursorPlace()
}

// cursorPlace is the cursor's place, or in an empty tree the one it had when
// the filter went on.
func (m *Model) cursorPlace() place {
	if len(m.lines) == 0 {
		return m.filter.home
	}
	return place{key: keyOf(m.cursorLine()), row: m.displayRow(m.cursor) - m.top}
}

// foundPlace is the cursor's row, to be shown in the middle of the pane among
// the rows a filter hid, or in an empty tree the place from before the filter.
func (m *Model) foundPlace() place {
	at := m.cursorPlace()
	if len(m.lines) > 0 {
		at.row = m.treeHeight() / 2
	}
	return at
}

// homePlace is where the cursor was when the filter went on: its place now
// while none is.
func (m *Model) homePlace() place {
	if m.filter.on() {
		return m.filter.home
	}
	return m.cursorPlace()
}

// applyFilter puts f in place of the filter and the cursor on the first of
// want that has a line, and reports whether one had. When that ends the
// filter, folds are back, but for the categories of the task the cursor goes
// to and of the marked ones.
func (m *Model) applyFilter(f filter, want ...place) bool {
	m.filter = f
	if !f.on() {
		b := m.src.Board()
		drawn := map[string]bool{}
		for _, t := range render.Matches(b, m.visibility(func(*task.Task) bool { return true })) {
			drawn[t.ID] = true
		}
		for _, p := range want {
			if p.key.id == "" {
				break // a header shows folded, too
			}
			if drawn[p.key.id] {
				delete(m.folded, m.rootCat(p.key.id))
				break
			}
		}
		for id := range m.marked {
			delete(m.folded, m.rootCat(id))
		}
	}
	m.rebuild()
	for _, p := range want {
		if i := m.find(p.key); i >= 0 {
			m.moveTo(i)
			m.top = m.displayRow(i) - p.row
			m.scroll()
			return true
		}
	}
	return false
}

// toFirstMatch puts the cursor on the first match, if there is one, with as
// much of the tree above it as fits.
func (m *Model) toFirstMatch() {
	if i := m.firstMatch(); i >= 0 {
		m.top = 0
		m.moveTo(i)
	}
}

// firstMatch is the first line that matches the filter, or -1.
func (m *Model) firstMatch() int {
	for i, l := range m.lines {
		if l.TaskID != "" && !l.Dim {
			return i
		}
	}
	return -1
}

// startFilter is / and ctrl+f: it asks for the filter's text and narrows the tree as it
// is typed. Every text starts from the marks and the kept rows of the moment
// the prompt opened, so widening it again brings back what narrowing dropped.
func (m *Model) startFilter() {
	orig, marks, at := m.filter, maps.Clone(m.marked), m.cursorPlace()
	orig.kept, orig.home = maps.Clone(m.filter.kept), m.homePlace()
	change := func(text string, want ...place) {
		f := filter{text: text, view: orig.view, home: orig.home}
		if text == orig.text {
			f.kept = maps.Clone(orig.kept)
		}
		m.marked = maps.Clone(marks)
		m.applyFilter(f, want...)
		// The text the prompt opened with keeps the place it opened at.
		if text != orig.text && strings.TrimSpace(text) != "" {
			m.toFirstMatch()
		}
	}
	m.ask(prompt{
		badge:    orig.marker(),
		line:     newLineEdit(orig.text),
		change:   func(text string) { change(text, at, orig.home) },
		complete: func(text []rune, pos int) offer { return m.tagOffer(orig.view, text, pos) },
		cancel: func() {
			back := at
			if strings.TrimSpace(m.filter.text) != "" && len(m.lines) > 0 {
				back = m.foundPlace()
			}
			change("", back, orig.home)
		},
		submit: func(string) tea.Cmd {
			if m.filter.on() && m.filter.text != orig.text {
				m.toFirstMatch()
			}
			return nil
		},
		stays: func() bool { return len(m.lines) == 0 },
	})
}
