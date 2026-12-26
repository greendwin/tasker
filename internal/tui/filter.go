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
	// home is the line the cursor was on when the filter went on.
	home lineKey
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
	q := task.Query{Text: m.filter.text, All: true}
	switch m.filter.view {
	case viewActive:
		q.Statuses = []task.Status{task.StatusInProgress, task.StatusInReview}
	case viewReview:
		q.Statuses = []task.Status{task.StatusInReview}
	}
	match, kept := q.Matcher(m.src.Board()), m.filter.kept
	if m.filter.view == viewTodo {
		text, todo := match, render.HasTodo("")
		match = func(t *task.Task) bool { return todo(t) && text(t) }
	}
	return func(t *task.Task) bool { return kept[t.ID] || match(t) }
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

// setFilter narrows the tree to text and view. The cursor keeps its row, or
// goes back to where it was before the filter when it has none.
func (m *Model) setFilter(text string, view filterView) {
	m.applyFilter(filter{text: text, view: view}, m.cursorOrHome())
}

// toggleView narrows the tree to v, or ends v when it is on.
func (m *Model) toggleView(v filterView) {
	if m.filter.view == v {
		v = viewAll
	}
	m.setFilter(m.filter.text, v)
}

func (m *Model) clearFilter() { m.setFilter("", viewAll) }

// cursorOrHome is the cursor's line, or in an empty tree the line it was on
// when the filter went on.
func (m *Model) cursorOrHome() lineKey {
	if len(m.lines) == 0 {
		return m.filter.home
	}
	return keyOf(m.cursorLine())
}

// applyFilter puts f in place of the filter and the cursor on the first of
// want that has a line. When that ends the filter, folds are back, but for the
// categories of the task the cursor goes to and of the marked ones.
func (m *Model) applyFilter(f filter, want ...lineKey) {
	f.home = m.filter.home
	if !m.filter.on() {
		f.home = keyOf(m.cursorLine())
	}
	m.filter = f
	if !f.on() {
		b := m.src.Board()
		for _, k := range want {
			if b.Tasks[k.id] != nil {
				delete(m.folded, m.rootCat(k.id))
				break
			}
		}
		for id := range m.marked {
			delete(m.folded, m.rootCat(id))
		}
	}
	m.rebuild()
	for _, k := range want {
		if i := m.find(k); i >= 0 {
			m.moveTo(i)
			return
		}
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
	orig, marks, at := m.filter, maps.Clone(m.marked), m.cursorOrHome()
	orig.kept = maps.Clone(m.filter.kept)
	change := func(text string) {
		f := filter{text: text, view: orig.view}
		if text == orig.text {
			f.kept = maps.Clone(orig.kept)
		}
		m.marked = maps.Clone(marks)
		m.applyFilter(f, at, m.filter.home)
		if strings.TrimSpace(text) != "" {
			if i := m.firstMatch(); i >= 0 {
				m.moveTo(i)
			}
		}
	}
	m.ask(prompt{
		badge:  orig.marker(),
		line:   newLineEdit(orig.text),
		change: change,
		cancel: func() { change("") },
		submit: func(string) tea.Cmd {
			if m.filter.on() {
				if i := m.firstMatch(); i >= 0 {
					m.moveTo(i)
				}
			}
			return nil
		},
	})
}
