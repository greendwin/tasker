package tui

import (
	"errors"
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
