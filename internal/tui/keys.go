package tui

import (
	"slices"
	"sort"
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
	ctxFilter                    // a filter is on (added likewise)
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

var groupNames = [...]string{"moving around", "status", "editing", "labels and comments", "marking and moving", "view"}

// groupNote follows a group's heading in the key window.
var groupNote = [len(groupNames)]string{groupStatus: "(press again to reset)"}

// groupFlow is how many items a group puts side by side on each key window
// line; 0 is one per line, the key texts in an aligned column.
var groupFlow = [len(groupNames)]int{groupStatus: 3}

// binding is one row of the key table: the keys, how they are shown and what
// they do.
type binding struct {
	keys   []string              // as tea.KeyPressMsg.String() spells them
	show   string                // how the bar, and the window unless win is set, print the key: "s", "ctrl+↑ ↓"
	win    string                // the key window's key text when it is not show: a pair, "k j"
	joined bool                  // drawn on the key window line of the binding above it, which names it in win
	group  keyGroup              //
	when   keyCtx                // the binding acts when when&m.keyCtx() != 0
	help   string                // the key window's wording of its line; "" when joined
	hint   func(m *Model) string // the bar's wording at the cursor; nil or "" keeps it out
	rank   int                   // order in the bar, lower first
	// shiftHint and shiftRank are hint and rank for the bar shown while Shift
	// is held.
	shiftHint func(m *Model) string
	shiftRank int
	// onStub is whether the key acts with a stub among its targets. The keys
	// that write do not, so their hints are left out there.
	onStub bool
	run    func(m *Model, k string) tea.Cmd
}

// act wraps a key that only changes the model.
func act(f func(m *Model)) func(m *Model, k string) tea.Cmd {
	return func(m *Model, _ string) tea.Cmd { f(m); return nil }
}

// setStatus is the binding of a key that sets a status; on a task already in
// that status it resets to pending (see toggled).
func setStatus(s task.Status) func(m *Model, k string) tea.Cmd {
	return func(m *Model, k string) tea.Cmd {
		m.applyStatus(m.toggled(s), k)
		return nil
	}
}

// unmarked is a hint that shows only while there are no marks.
func unmarked(word string) func(m *Model) string {
	return func(m *Model) string {
		if len(m.marked) > 0 {
			return ""
		}
		return word
	}
}

func markedOnly(word string) func(m *Model) string {
	return func(m *Model) string {
		if len(m.marked) == 0 {
			return ""
		}
		return word
	}
}

func onTask(word string) func(m *Model) string {
	return func(m *Model) string {
		if m.keyCtx()&ctxTask == 0 {
			return ""
		}
		return unmarked(word)(m)
	}
}

// openHint shows on a task with an image to open.
func openHint(m *Model) string {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if m.opts.OpenImages == nil || t == nil || !slices.ContainsFunc(t.KeptFiles(), task.File.IsImage) {
		return ""
	}
	return unmarked("open")(m)
}

// onTargets is a hint that shows where there is something to act on: a task
// row, or marks anywhere.
func onTargets(word string) func(m *Model) string {
	return func(m *Model) string {
		if m.keyCtx()&(ctxTask|ctxMarked) == 0 {
			return ""
		}
		return word
	}
}

// statusHint is the hint of a status key: the verb for a plain set (always
// with marks), "reset" on a task already in s, nothing when the key would
// change nothing or the cursor is not on a task.
func statusHint(s task.Status, verb string) func(m *Model) string {
	return func(m *Model) string {
		if len(m.marked) > 0 {
			return verb
		}
		if m.keyCtx()&ctxTask == 0 {
			return ""
		}
		t := m.src.Board().Tasks[m.cursorLine().TaskID]
		if t == nil {
			return ""
		}
		switch {
		case m.toggled(s) == t.Status:
			return ""
		case t.Status == s:
			return "reset"
		}
		return verb
	}
}

// newCategoryHint is N's hint, in both bars.
func newCategoryHint(m *Model) string {
	if m.keyCtx()&ctxTask != 0 {
		return ""
	}
	return unmarked("new category")(m)
}

// moveHint is m's hint: on what it moves, the targets or a category. It
// refuses the virtual groups.
func moveHint(m *Model) string {
	if h := onTargets("move")(m); h != "" {
		return h
	}
	if notACategoryMsg(m.cursorLine().Cat) != "" {
		return ""
	}
	return "move"
}

// tableOf is the bindings with a hint, in rank order, where of picks which of
// a binding's hints and ranks is meant; it points into keyTable's slice.
func tableOf(of func(b *binding) (hint func(m *Model) string, rank int)) []*binding {
	table := keyTable()
	var bs []*binding
	for i := range table {
		if h, _ := of(&table[i]); h != nil {
			bs = append(bs, &table[i])
		}
	}
	sort.SliceStable(bs, func(i, j int) bool {
		_, a := of(bs[i])
		_, b := of(bs[j])
		return a < b
	})
	return bs
}

// hintTable is the bindings of the usual bar, and shiftHintTable those of the
// bar shown while Shift is held.
var (
	hintTable = sync.OnceValue(func() []*binding {
		return tableOf(func(b *binding) (func(m *Model) string, int) { return b.hint, b.rank })
	})
	shiftHintTable = sync.OnceValue(func() []*binding {
		return tableOf(func(b *binding) (func(m *Model) string, int) { return b.shiftHint, b.shiftRank })
	})
)

var keyTable = sync.OnceValue(func() []binding {
	return []binding{
		{keys: []string{"up", "k"}, show: "k", win: "k j", group: groupNav, when: ctxAny, help: "up / down",
			run: act(func(m *Model) { m.moveTo(m.cursor - 1) })},
		{keys: []string{"down", "j"}, show: "j", joined: true, group: groupNav, when: ctxAny,
			run: act(func(m *Model) { m.moveTo(m.cursor + 1) })},
		{keys: []string{"ctrl+up", "ctrl+down"}, show: "ctrl+↑ ↓", group: groupNav, when: ctxAny, help: "previous / next category",
			run: func(m *Model, k string) tea.Cmd {
				dir := 1
				if k == "ctrl+up" {
					dir = -1
				}
				m.moveTo(m.headerStep(dir))
				return nil
			}},
		{keys: []string{"home", "g"}, show: "g", win: "g G", group: groupNav, when: ctxAny, help: "top / bottom",
			run: act(func(m *Model) { m.moveTo(0) })},
		{keys: []string{"end", "G"}, show: "G", joined: true, group: groupNav, when: ctxAny,
			run: act(func(m *Model) { m.moveTo(len(m.lines) - 1) })},
		{keys: []string{"pgup"}, show: "pgup", win: "pgup pgdn", group: groupNav, when: ctxAny, help: "page up / down",
			run: act(func(m *Model) {
				if r := m.displayRow(m.cursor); r >= 0 {
					m.moveTo(m.lineAtRow(r-max(m.treeHeight(), 1), false))
				}
			})},
		{keys: []string{"pgdown"}, show: "pgdown", joined: true, group: groupNav, when: ctxAny,
			run: act(func(m *Model) {
				if r := m.displayRow(m.cursor); r >= 0 {
					m.moveTo(m.lineAtRow(r+max(m.treeHeight(), 1), true))
				}
			})},
		{keys: []string{"enter"}, show: "enter", win: "enter e", group: groupEdit, when: ctxTask, help: "edit the title", rank: 7,
			hint: unmarked("edit"),
			run:  act(func(m *Model) { m.startEdit(m.cursorLine()) })},
		{keys: []string{"e"}, show: "e", joined: true, group: groupEdit, when: ctxAny,
			run: act(func(m *Model) { m.startEdit(m.cursorLine()) })},
		{keys: []string{"enter"}, show: "enter", group: groupEdit, when: ctxHeader, help: "rename (on a category)", rank: 7,
			hint: func(m *Model) string {
				if notACategoryMsg(m.cursorLine().Cat) != "" {
					return ""
				}
				return unmarked("rename")(m)
			},
			run: act(func(m *Model) { m.startEdit(m.cursorLine()) })},
		{keys: []string{"E"}, show: "E", group: groupEdit, when: ctxAny, help: "edit in the editor",
			shiftRank: 2, shiftHint: onTask("editor"),
			run: func(m *Model, _ string) tea.Cmd { return m.editTask() }},
		{keys: []string{"c"}, show: "c", win: "c C", group: groupEdit, when: ctxAny, help: "new task / subtask", rank: 9,
			hint: func(m *Model) string {
				if _, refuse := m.createSpot(false); refuse != nil {
					return ""
				}
				if m.keyCtx()&ctxTask != 0 {
					return unmarked("new")(m)
				}
				return unmarked("new story")(m)
			},
			run: act(func(m *Model) { m.create(false) })},
		{keys: []string{"C"}, show: "C", joined: true, group: groupEdit, when: ctxAny,
			shiftRank: 1, shiftHint: func(m *Model) string {
				if _, refuse := m.createSpot(true); refuse != nil {
					return ""
				}
				return onTask("new subtask")(m)
			},
			run: act(func(m *Model) { m.create(true) })},
		{keys: []string{"N"}, show: "N", group: groupEdit, when: ctxAny, help: "new category", rank: 10, hint: newCategoryHint,
			shiftRank: 3, shiftHint: newCategoryHint,
			run: act((*Model).newCategory)},
		{keys: []string{"u"}, show: "u", win: "u U", group: groupEdit, when: ctxAny, help: "undo / redo", rank: 16, hint: undoHint, onStub: true,
			run: act(func(m *Model) { m.revertLast(undoing, 0) })},
		{keys: []string{"U"}, show: "U", joined: true, group: groupEdit, when: ctxAny, onStub: true,
			shiftRank: 10, shiftHint: redoHint,
			run: act(func(m *Model) { m.revertLast(redoing, 0) })},
		{keys: []string{"/", "ctrl+f"}, show: "/", win: "/ ctrl+f", group: groupView, when: ctxAny, help: "filter: #tag, !not", onStub: true,
			run: act((*Model).startFilter)},
		{keys: []string{"f2"}, show: "F2", win: "F2 F3 F4", group: groupView, when: ctxAny, help: "active / todo / review", onStub: true,
			run: act(func(m *Model) { m.toggleView(viewActive) })},
		{keys: []string{"f3"}, show: "F3", joined: true, group: groupView, when: ctxAny, onStub: true,
			run: act(func(m *Model) { m.toggleView(viewTodo) })},
		{keys: []string{"f4"}, show: "F4", joined: true, group: groupView, when: ctxAny, onStub: true,
			run: act(func(m *Model) { m.toggleView(viewReview) })},
		{keys: []string{"ctrl+s"}, show: "ctrl+s", win: "ctrl+s t r", group: groupView, when: ctxAny, help: "the same three", onStub: true,
			run: act(func(m *Model) { m.toggleView(viewActive) })},
		{keys: []string{"ctrl+t"}, show: "ctrl+t", joined: true, group: groupView, when: ctxAny, onStub: true,
			run: act(func(m *Model) { m.toggleView(viewTodo) })},
		{keys: []string{"ctrl+r"}, show: "ctrl+r", joined: true, group: groupView, when: ctxAny, onStub: true,
			run: act(func(m *Model) { m.toggleView(viewReview) })},
		{keys: []string{"tab"}, show: "tab", group: groupView, when: ctxAny, help: "details",
			run: act(func(m *Model) { m.detail = !m.detail })},
		{keys: []string{"ctrl+d"}, show: "ctrl+d", win: "ctrl+d u", group: groupNav, when: ctxAny, help: "scroll details down / up",
			run: act(func(m *Model) { m.scrollDetail(m.treeHeight() / 2) })},
		{keys: []string{"ctrl+u"}, show: "ctrl+u", joined: true, group: groupNav, when: ctxAny,
			run: act(func(m *Model) { m.scrollDetail(-m.treeHeight() / 2) })},
		{keys: []string{"left", "h"}, show: "h", win: "h l", group: groupNav, when: ctxHeader, help: "fold / unfold", rank: 8,
			hint: func(m *Model) string {
				if m.filter.on() || m.folded[m.cursorLine().Cat] {
					return ""
				}
				return unmarked("fold")(m)
			},
			run: act(func(m *Model) { m.foldKey(true) })},
		{keys: []string{"right", "l"}, show: "l", joined: true, group: groupNav, when: ctxHeader, rank: 8,
			hint: func(m *Model) string {
				if m.filter.on() || !m.folded[m.cursorLine().Cat] {
					return ""
				}
				return unmarked("unfold")(m)
			},
			run: act(func(m *Model) { m.foldKey(false) })},
		{keys: []string{"space"}, show: "space", win: "space J K", group: groupMove, when: ctxAny, help: "mark, go down / up", rank: 11, hint: onTask("mark"), onStub: true,
			run: act(func(m *Model) {
				m.toggleMark()
				m.moveTo(m.cursor + 1)
			})},
		{keys: []string{"J", "shift+down"}, show: "J", joined: true, group: groupMove, when: ctxAny, onStub: true,
			shiftRank: 6, shiftHint: func(m *Model) string {
				if m.keyCtx()&ctxTask == 0 {
					return ""
				}
				return "mark"
			},
			run: act(func(m *Model) { m.markAndGo(1) })},
		{keys: []string{"K", "shift+up"}, show: "K", joined: true, group: groupMove, when: ctxAny, onStub: true,
			run: act(func(m *Model) { m.markAndGo(-1) })},
		{keys: []string{"esc"}, show: "esc", group: groupMove, when: ctxFilter | ctxMarked, help: "clear filter / marks", rank: 1, hint: func(*Model) string { return "clear" }, onStub: true,
			run: act(func(m *Model) {
				if m.filter.on() {
					m.clearFilter()
					return
				}
				clear(m.marked)
			})},
		{keys: []string{"s"}, show: "s", group: groupStatus, when: ctxAny, help: "start", rank: 2, hint: statusHint(task.StatusInProgress, "start"), run: setStatus(task.StatusInProgress)},
		{keys: []string{"S"}, show: "S", group: groupStatus, when: ctxAny, help: "review", rank: 3, hint: markedOnly("review"),
			shiftRank: 7, shiftHint: statusHint(task.StatusInReview, "review"),
			run: setStatus(task.StatusInReview)},
		{keys: []string{"d"}, show: "d", group: groupStatus, when: ctxAny, help: "done", rank: 4, hint: statusHint(task.StatusDone, "done"), run: setStatus(task.StatusDone)},
		{keys: []string{"x"}, show: "x", group: groupStatus, when: ctxAny, help: "cancel", rank: 5, hint: markedOnly("cancel"), run: setStatus(task.StatusCancelled)},
		{keys: []string{"R"}, show: "R", group: groupStatus, when: ctxAny, help: "reset", rank: 6, hint: markedOnly("reset"),
			shiftRank: 8, shiftHint: statusHint(task.StatusPending, "reset"),
			run: setStatus(task.StatusPending)},
		{keys: []string{"t"}, show: "t", group: groupNotes, when: ctxAny, help: "toggle todo",
			run: act((*Model).toggleTodo)},
		{keys: []string{"L"}, show: "L", win: "L n", group: groupNotes, when: ctxAny, help: "edit labels / comment",
			shiftRank: 4, shiftHint: onTargets("labels"),
			run: act((*Model).editLabels)},
		{keys: []string{"n"}, show: "n", joined: true, group: groupNotes, when: ctxAny,
			run: func(m *Model, _ string) tea.Cmd { return m.addComment() }},
		// Windows Terminal keeps ctrl+v for its own paste, hence alt+v.
		{keys: []string{"ctrl+v", "alt+v"}, show: "ctrl+v", win: "ctrl+v p o", group: groupNotes, when: ctxAny, help: "attach / open image",
			run: func(m *Model, _ string) tea.Cmd { return m.attachFile() }},
		{keys: []string{"p"}, show: "p", joined: true, group: groupNotes, when: ctxAny,
			run: func(m *Model, _ string) tea.Cmd { return m.attachFile() }},
		{keys: []string{"o"}, show: "o", joined: true, group: groupNotes, when: ctxAny, rank: 8, hint: openHint,
			run: func(m *Model, _ string) tea.Cmd { return m.openFiles() }},
		{keys: []string{"m"}, show: "m", win: "m M", group: groupMove, when: ctxAny, help: "move / under a parent", rank: 12,
			hint: moveHint,
			run:  act((*Model).startMove)},
		{keys: []string{"M"}, show: "M", joined: true, group: groupMove, when: ctxAny,
			shiftRank: 5, shiftHint: onTargets("move under"),
			run: act((*Model).reparent)},
		{keys: []string{"y"}, show: "y", group: groupMove, when: ctxAny, help: "copy the ref", rank: 14, hint: markedOnly("copy refs"), onStub: true,
			run: func(m *Model, _ string) tea.Cmd { return m.yank() }},
		{keys: []string{"#"}, show: "#", group: groupMove, when: ctxAny, help: "set the category", rank: 13, hint: markedOnly("cat"),
			run: act((*Model).setCategory)},
		{keys: []string{"a"}, show: "a", win: "a A", group: groupView, when: ctxAny, help: "closed: subtasks / all",
			run: act(func(m *Model) { m.toggleShown(m.cursorLine()) })},
		{keys: []string{"A"}, show: "A", joined: true, group: groupView, when: ctxAny, onStub: true,
			shiftRank: 9, shiftHint: func(m *Model) string {
				if m.all {
					return unmarked("hide closed")(m)
				}
				return unmarked("show closed")(m)
			},
			run: act((*Model).toggleAll)},
		{keys: []string{"f5"}, show: "F5", group: groupView, when: ctxAny, help: "sync the board", rank: 15, hint: syncHint, onStub: true,
			run: func(m *Model, _ string) tea.Cmd { return m.startSync() }},
		{keys: []string{"?"}, show: "?", win: "? q", group: groupView, when: ctxAny, help: "keys / quit",
			run: act(func(m *Model) { m.mode = modeKeys })},
		{keys: []string{"q", "ctrl+c"}, show: "q", joined: true, group: groupView, when: ctxAny,
			run: func(m *Model, _ string) tea.Cmd { return m.quit() }},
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
	if m.filter.on() {
		c |= ctxFilter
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
