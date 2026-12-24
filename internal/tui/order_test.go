package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

const (
	idAG4 = "8ag4000000000000000000000000000000000ag4"
	idZZ2 = "9zz2000000000000000000000000000000000zz2"
)

// orderModel is the standard board with a pending ag4 last under ab1, and
// with an extra uncategorised root zz2 when extraRoot is set.
func orderModel(t *testing.T, extraRoot bool) (*Model, *fakeSource) {
	t.Helper()
	specs := append(standardSpecs(), taskSpec{id: idAG4, alias: "ag4", title: "Audit log", parent: idAB1, ord: "d", status: task.StatusPending})
	if extraRoot {
		specs = append(specs, taskSpec{id: idZZ2, alias: "zz2", title: "More loose ends", ord: "d", status: task.StatusPending})
	}
	src := source(board(t, specs...))
	return sized(New(src, Options{}), 80, 20), src
}

func TestJMovesAfterTheNextVisibleSibling(t *testing.T) {
	m, src := orderModel(t, false)
	cursorTo(t, m, idAD7, "")
	send(m, "J")
	wantCalls(t, src, "Order "+idAE2+" ["+idAD7+"]")
	if got := m.cursorLine().TaskID; got != idAD7 {
		t.Errorf("cursor on %q", got)
	}
}

func TestJAtTheBottomWritesNothing(t *testing.T) {
	m, src := orderModel(t, false)
	cursorTo(t, m, idAG4, "")
	send(m, "J")
	wantCalls(t, src)
	if m.msg != "" {
		t.Errorf("status = %q", m.msg)
	}
}

func TestKAfterTheSiblingTwoUp(t *testing.T) {
	m, src := orderModel(t, false)
	cursorTo(t, m, idAG4, "")
	send(m, "K")
	wantCalls(t, src, "Order "+idAD7+" ["+idAG4+"]")
}

func TestKToTheFrontUsesOrderFront(t *testing.T) {
	m, src := orderModel(t, false)
	cursorTo(t, m, idAE2, "")
	send(m, "K")
	wantCalls(t, src, "OrderFront ["+idAE2+"]")
}

func TestKOnTheFirstVisibleWritesNothing(t *testing.T) {
	m, src := orderModel(t, false)
	cursorTo(t, m, idAD7, "")
	send(m, "K")
	wantCalls(t, src)
}

func TestKSkipsOnlyVisibleRows(t *testing.T) {
	m, src := orderModel(t, false)
	send(m, "a")
	cursorTo(t, m, idAD7, "")
	send(m, "K")
	wantCalls(t, src, "OrderFront ["+idAD7+"]")
}

func TestRootsStayInTheirCategory(t *testing.T) {
	m, src := orderModel(t, true)
	cursorTo(t, m, idAB1, "")
	send(m, "J", "K")
	cursorTo(t, m, idCJ5, "")
	send(m, "K")
	wantCalls(t, src)

	cursorTo(t, m, idZZ2, "")
	send(m, "K")
	wantCalls(t, src, "OrderFront ["+idZZ2+"]")
}

func TestMarkedBlockMovesTogether(t *testing.T) {
	m, src := orderModel(t, false)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idAE2, "")
	send(m, "space", "J")
	wantCalls(t, src, "Order "+idAG4+" ["+idAD7+" "+idAE2+"]")
	if len(m.marked) != 2 {
		t.Errorf("marks = %v", m.marked)
	}
}

// A marked set with unmarked siblings between its members gathers into one
// block: the call names the targets in tree order, and the anchor is found
// past the outermost target, skipping the targets themselves.
func TestNonContiguousMarksGatherIntoABlock(t *testing.T) {
	const (
		idAH5 = "bah5000000000000000000000000000000000ah5"
		idAI6 = "cai6000000000000000000000000000000000ai6"
	)
	// Visible siblings under ab1: ad7, ae2, ag4, ah5, ai6 (ac3 is done).
	build := func() (*Model, *fakeSource) {
		specs := append(standardSpecs(),
			taskSpec{id: idAG4, alias: "ag4", title: "Audit log", parent: idAB1, ord: "d"},
			taskSpec{id: idAH5, alias: "ah5", title: "Rate limits", parent: idAB1, ord: "e"},
			taskSpec{id: idAI6, alias: "ai6", title: "Lockout", parent: idAB1, ord: "f"},
		)
		src := source(board(t, specs...))
		return sized(New(src, Options{}), 80, 20), src
	}
	mark := func(t *testing.T, m *Model, ids ...string) {
		t.Helper()
		for _, id := range ids {
			cursorTo(t, m, id, "")
			send(m, "space")
		}
	}

	for _, tc := range []struct {
		name, key string
		marks     []string
		want      []string
	}{
		{"J past the block", "J", []string{idAD7, idAG4}, []string{"Order " + idAH5 + " [" + idAD7 + " " + idAG4 + "]"}},
		{"J at the bottom", "J", []string{idAG4, idAI6}, nil},
		{"K to the front", "K", []string{idAE2, idAH5}, []string{"OrderFront [" + idAE2 + " " + idAH5 + "]"}},
		{"K after the sibling two up", "K", []string{idAG4, idAI6}, []string{"Order " + idAD7 + " [" + idAG4 + " " + idAI6 + "]"}},
		{"K at the top", "K", []string{idAD7, idAG4}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, src := build()
			mark(t, m, tc.marks...)
			send(m, tc.key)
			wantCalls(t, src, tc.want...)
			if m.msg != "" {
				t.Errorf("status = %q", m.msg)
			}
		})
	}
}

func TestMarkedNonSiblingsRefuse(t *testing.T) {
	m, src := orderModel(t, false)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idAF9, "")
	send(m, "space", "J")
	wantCalls(t, src)
	if m.msg != "marked tasks are not siblings" || !m.msgWarn {
		t.Errorf("status = %q warn=%v", m.msg, m.msgWarn)
	}
}

func TestReorderErrorKeepsMarks(t *testing.T) {
	m, src := orderModel(t, false)
	src.writeErr = errors.New("tasker: boom")
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idAD7, "")
	send(m, "J")
	if !m.msgWarn || m.msg != "boom" || len(m.marked) != 1 {
		t.Errorf("status = %q warn=%v marks=%v", m.msg, m.msgWarn, m.marked)
	}
}

// Command heals the board, which may reload it: if another process removed
// the anchor meanwhile, the summary is still built, with the short id.
func TestOrderSummarySurvivesAVanishedAnchor(t *testing.T) {
	specs := append(standardSpecs(), taskSpec{id: idAG4, alias: "ag4", title: "Audit log", parent: idAB1, ord: "d", status: task.StatusPending})
	var without []taskSpec
	for _, s := range specs {
		if s.id != idAE2 && s.parent != idAE2 {
			without = append(without, s)
		}
	}
	src := source(board(t, specs...), board(t, without...))
	src.heal = func() { _ = src.Reload() }
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, idAD7, "")
	send(m, "J")
	if src.summary.Target != "after "+idAE2[:7] {
		t.Errorf("target = %q", src.summary.Target)
	}
}

// Marks win over the cursor: J on a category header with rows marked orders
// the marked rows, and the categories stay as they are.
func TestJOnAHeaderWithMarksOrdersTheMarks(t *testing.T) {
	t.Parallel()
	m, src := orderModel(t, false)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, "", "legacy:backend")
	sized(m, 200, 20)
	if got := statusLine(m); !strings.Contains(got, "J K order") {
		t.Errorf("status bar = %q, want J K hinted: it acts on the marks", got)
	}
	send(m, "J")
	wantCalls(t, src, "Order "+idAE2+" ["+idAD7+"]")
	if !m.marked[idAD7] {
		t.Error("marks dropped")
	}
}

// On a task row too, sibling marks are what J K order, and the bar says so:
// on a row of its own siblings or anywhere else.
func TestJKHintedOnTaskRowsWithSiblingMarks(t *testing.T) {
	t.Parallel()
	for _, at := range []string{idAD7, idCJ5} {
		m, _ := orderModel(t, false)
		for _, id := range []string{idAD7, idAE2} {
			cursorTo(t, m, id, "")
			send(m, "space")
		}
		cursorTo(t, m, at, "")
		sized(m, 200, 20)
		if got := statusLine(m); !strings.Contains(got, "J K order") {
			t.Errorf("on %s: status bar = %q, want J K hinted", at, got)
		}
	}
}

// Marks that are not siblings refuse J K, so the bar does not offer them.
func TestNoOrderHintForMarksThatAreNotSiblings(t *testing.T) {
	t.Parallel()
	m, src := orderModel(t, false)
	for _, id := range []string{idAD7, idZZ1} {
		cursorTo(t, m, id, "")
		send(m, "space")
	}
	cursorTo(t, m, idAE2, "")
	sized(m, 200, 20)
	if got := statusLine(m); strings.Contains(got, "J K") {
		t.Errorf("on a task: status bar = %q offers J K", got)
	}
	cursorTo(t, m, "", "legacy:backend")
	if got := statusLine(m); strings.Contains(got, "J K") {
		t.Errorf("status bar = %q offers J K", got)
	}
	send(m, "J")
	wantCalls(t, src)
	if m.msg != "marked tasks are not siblings" {
		t.Errorf("msg %q", m.msg)
	}
}
