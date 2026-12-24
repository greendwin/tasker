package tui

import (
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/task"
)

// keyCtx is where the cursor stands, as a set of bits a binding matches against.
type keyCtx uint8

const (
	ctxTask   keyCtx = 1 << iota // cursor on a task row
	ctxHeader                    // cursor on a category header
	ctxEmpty                     // empty tree
	ctxMarked                    // marks exist (added on top of the row's context)
	ctxAny    = ctxTask | ctxHeader | ctxEmpty
)

type keyGroup int

const (
	groupNav keyGroup = iota
	groupStatus
	groupEdit
	groupNotes
	groupMove
	groupView
)

var groupNames = [...]string{"moving around", "status", "editing", "labels and comments", "moving tasks", "view"}

// binding is one row of the key table: the keys, how they are shown and what
// they do.
type binding struct {
	keys  []string              // as tea.KeyPressMsg.String() spells them
	show  string                // how the bar and the window print the key: "s", "J K"
	group keyGroup              //
	when  keyCtx                // the binding acts when when&m.keyCtx() != 0
	help  string                // the key window's wording
	hint  func(m *Model) string // the bar's wording at the cursor; nil or "" keeps it out
	rank  int                   // order in the bar, lower first
	run   func(m *Model, k string) tea.Cmd
}

// act wraps a key that only changes the model.
func act(f func(m *Model)) func(m *Model, k string) tea.Cmd {
	return func(m *Model, _ string) tea.Cmd { f(m); return nil }
}

// setStatus is the binding of a key that sets a status.
func setStatus(s task.Status) func(m *Model, k string) tea.Cmd {
	return act(func(m *Model) { m.applyStatus(s) })
}

var keyTable = sync.OnceValue(func() []binding {
	return []binding{
		{keys: []string{"q", "ctrl+c"}, show: "q", group: groupView, when: ctxAny, help: "quit",
			run: func(*Model, string) tea.Cmd { return tea.Quit }},
		{keys: []string{"up", "k"}, show: "k", group: groupNav, when: ctxAny, help: "move up",
			run: act(func(m *Model) { m.moveTo(m.cursor - 1) })},
		{keys: []string{"down", "j"}, show: "j", group: groupNav, when: ctxAny, help: "move down",
			run: act(func(m *Model) { m.moveTo(m.cursor + 1) })},
		{keys: []string{"home", "g"}, show: "g", group: groupNav, when: ctxAny, help: "go to the top",
			run: act(func(m *Model) { m.moveTo(0) })},
		{keys: []string{"end", "G"}, show: "G", group: groupNav, when: ctxAny, help: "go to the bottom",
			run: act(func(m *Model) { m.moveTo(len(m.lines) - 1) })},
		{keys: []string{"pgup"}, show: "pgup", group: groupNav, when: ctxAny, help: "page up",
			run: act(func(m *Model) {
				m.moveTo(m.lineAtRow(m.displayRow(m.cursor)-max(m.treeHeight(), 1), false))
			})},
		{keys: []string{"pgdown"}, show: "pgdown", group: groupNav, when: ctxAny, help: "page down",
			run: act(func(m *Model) {
				m.moveTo(m.lineAtRow(m.displayRow(m.cursor)+max(m.treeHeight(), 1), true))
			})},
		{keys: []string{"enter"}, show: "enter", group: groupNav, when: ctxHeader, help: "fold or unfold the category",
			run: act(func(m *Model) {
				cat := m.cursorLine().Cat
				m.fold(cat, !m.folded[cat])
			})},
		{keys: []string{"enter"}, show: "enter", group: groupNav, when: ctxTask, help: "open the details",
			run: act(func(m *Model) { m.detail = true })},
		{keys: []string{"tab"}, show: "tab", group: groupView, when: ctxAny, help: "show or hide the details",
			run: act(func(m *Model) { m.detail = !m.detail })},
		{keys: []string{"ctrl+d"}, show: "ctrl+d", group: groupView, when: ctxAny, help: "scroll the details down",
			run: act(func(m *Model) { m.scrollDetail(m.treeHeight() / 2) })},
		{keys: []string{"ctrl+u"}, show: "ctrl+u", group: groupView, when: ctxAny, help: "scroll the details up",
			run: act(func(m *Model) { m.scrollDetail(-m.treeHeight() / 2) })},
		{keys: []string{"left", "h"}, show: "h", group: groupNav, when: ctxHeader, help: "fold the category",
			run: act(func(m *Model) { m.fold(m.cursorLine().Cat, true) })},
		{keys: []string{"right", "l"}, show: "l", group: groupNav, when: ctxHeader, help: "unfold the category",
			run: act(func(m *Model) { m.fold(m.cursorLine().Cat, false) })},
		{keys: []string{"space"}, show: "space", group: groupMove, when: ctxAny, help: "mark the task and go down",
			run: act(func(m *Model) {
				m.toggleMark()
				m.moveTo(m.cursor + 1)
			})},
		{keys: []string{"esc"}, show: "esc", group: groupMove, when: ctxMarked, help: "clear the marks",
			run: act(func(m *Model) { clear(m.marked) })},
		{keys: []string{"s"}, show: "s", group: groupStatus, when: ctxAny, help: "start", run: setStatus(task.StatusInProgress)},
		{keys: []string{"r"}, show: "r", group: groupStatus, when: ctxAny, help: "send to review", run: setStatus(task.StatusInReview)},
		{keys: []string{"d"}, show: "d", group: groupStatus, when: ctxAny, help: "mark done", run: setStatus(task.StatusDone)},
		{keys: []string{"x"}, show: "x", group: groupStatus, when: ctxAny, help: "cancel", run: setStatus(task.StatusCancelled)},
		{keys: []string{"o"}, show: "o", group: groupStatus, when: ctxAny, help: "reopen", run: setStatus(task.StatusPending)},
		{keys: []string{"c"}, show: "c", group: groupEdit, when: ctxAny, help: "create a task",
			run: act(func(m *Model) { m.create(false) })},
		{keys: []string{"C"}, show: "C", group: groupEdit, when: ctxAny, help: "create a subtask",
			run: act(func(m *Model) { m.create(true) })},
		{keys: []string{"N"}, show: "N", group: groupEdit, when: ctxAny, help: "create a category",
			run: act((*Model).newCategory)},
		{keys: []string{"e"}, show: "e", group: groupEdit, when: ctxAny, help: "edit the title",
			run: act(func(m *Model) { m.startEdit(m.cursorLine()) })},
		{keys: []string{"E"}, show: "E", group: groupEdit, when: ctxAny, help: "edit in the editor",
			run: func(m *Model, _ string) tea.Cmd { return m.editTask() }},
		{keys: []string{"t"}, show: "t", group: groupNotes, when: ctxAny, help: "toggle the todo label",
			run: act((*Model).toggleTodo)},
		{keys: []string{"L"}, show: "L", group: groupNotes, when: ctxAny, help: "edit the labels",
			run: act((*Model).editLabels)},
		{keys: []string{"n"}, show: "n", group: groupNotes, when: ctxAny, help: "add a comment",
			run: func(m *Model, _ string) tea.Cmd { return m.addComment() }},
		{keys: []string{"#"}, show: "#", group: groupMove, when: ctxAny, help: "set the category",
			run: act((*Model).setCategory)},
		{keys: []string{"m"}, show: "m", group: groupMove, when: ctxAny, help: "move",
			run: act((*Model).startMove)},
		{keys: []string{"M"}, show: "M", group: groupMove, when: ctxAny, help: "move under a parent",
			run: act((*Model).reparent)},
		{keys: []string{"J"}, show: "J", group: groupMove, when: ctxAny, help: "move down in the list",
			run: act(func(m *Model) { m.reorder(true) })},
		{keys: []string{"K"}, show: "K", group: groupMove, when: ctxAny, help: "move up in the list",
			run: act(func(m *Model) { m.reorder(false) })},
		{keys: []string{"a"}, show: "a", group: groupView, when: ctxAny, help: "show or hide its closed subtasks",
			run: act(func(m *Model) { m.toggleShown(m.cursorLine()) })},
		{keys: []string{"A"}, show: "A", group: groupView, when: ctxAny, help: "show or hide all closed tasks",
			run: act((*Model).toggleAll)},
	}
})

// keyCtx is the context the cursor stands in.
func (m *Model) keyCtx() keyCtx {
	var c keyCtx
	switch {
	case len(m.lines) == 0:
		c = ctxEmpty
	case m.isHeader(m.cursorLine()):
		c = ctxHeader
	default:
		c = ctxTask
	}
	if len(m.marked) > 0 {
		c |= ctxMarked
	}
	return c
}

// bindingFor is the first binding of k that acts in ctx, or nil.
func (m *Model) bindingFor(k string, ctx keyCtx) *binding {
	table := keyTable()
	for i := range table {
		b := &table[i]
		if b.when&ctx == 0 {
			continue
		}
		for _, bk := range b.keys {
			if bk == k {
				return b
			}
		}
	}
	return nil
}
