package tui

import (
	"errors"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

func typeText(m *Model, s string) {
	for _, r := range s {
		send(m, string(r))
	}
}

func TestCategoryPrefillsAndApplies(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "#")
	if got := statusRow(m); got != "category: backend" {
		t.Errorf("prompt = %q", got)
	}
	send(m, "ctrl+u")
	typeText(m, "api")
	send(m, "enter")
	wantCalls(t, src, "MoveToCategory "+idAB1+` "api"`)

	src = source(standardBoard(t))
	m = sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "#", "ctrl+u", "enter")
	wantCalls(t, src, "MoveToCategory "+idAB1+` ""`)
}

func TestCategoryRefusesABatchWithANonRoot(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, idAD7, "")
	send(m, "space", "#", "x", "enter")
	wantCalls(t, src)
	if got := m.msg; got != "only root stories have a category" {
		t.Errorf("status = %q", got)
	}
	if !m.msgWarn {
		t.Error("not warn style")
	}
}

func TestCategoryOnMarkedStories(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "#", "x", "enter")
	wantCalls(t, src, "MoveToCategory "+idCJ5+` "x"`, "MoveToCategory "+idZZ1+` "x"`)
	if len(m.marked) != 0 {
		t.Errorf("marks kept: %v", m.marked)
	}
}

func TestCategoryOnHeaderDoesNothing(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, "", "legacy:backend")
	send(m, "#")
	if m.mode != modeNormal {
		t.Error("prompt opened on a header")
	}
}

func TestReparentChecksAllBeforeMoving(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "m")
	typeText(m, " cj5 ")
	send(m, "enter")
	wantCalls(t, src,
		"CheckMove "+idAD7+" cj5", "CheckMove "+idZZ1+" cj5",
		"Move "+idAD7+` "cj5"`, "Move "+idZZ1+` "cj5"`)

	src = source(standardBoard(t))
	src.checkMoveErr = map[string]error{idZZ1: errors.New("tasker: cannot move\nunder itself")}
	m = sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "m")
	typeText(m, "cj5")
	send(m, "enter")
	wantCalls(t, src, "CheckMove "+idAD7+" cj5", "CheckMove "+idZZ1+" cj5")
	if got := m.msg; got != "cannot move; under itself" || !m.msgWarn {
		t.Errorf("status = %q warn=%t", got, m.msgWarn)
	}
	if len(m.marked) != 2 {
		t.Errorf("marks = %v", m.marked)
	}
}

func TestReparentToRoot(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAF9, "")
	send(m, "m", "enter")
	wantCalls(t, src, "CheckMove "+idAF9+" ", "Move "+idAF9+` ""`)
}

func TestReparentFailureMidBatch(t *testing.T) {
	src := source(standardBoard(t))
	src.writeErr, src.failAfter = errors.New("tasker: disk full"), 1
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "m")
	typeText(m, "cj5")
	send(m, "enter")
	wantCalls(t, src,
		"CheckMove "+idAD7+" cj5", "CheckMove "+idZZ1+" cj5",
		"Move "+idAD7+` "cj5"`, "Move "+idZZ1+` "cj5"`)
	if got := m.msg; got != "disk full" || !m.msgWarn {
		t.Errorf("status = %q", got)
	}
	if len(m.marked) != 2 {
		t.Errorf("marks = %v", m.marked)
	}
}

// movedToTooling is standardSpecs with ab1 moved into tooling, after cj5.
func movedToTooling(t *testing.T) *task.Board {
	specs := standardSpecs()
	specs[0].cat, specs[0].ord = "tooling", "d"
	return board(t, specs...)
}

// q6: the cursor follows the task it was on to its new place.
func TestCursorFollowsACategoryMove(t *testing.T) {
	src := source(standardBoard(t), movedToTooling(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAB1, "")
	send(m, "#", "ctrl+u")
	typeText(m, "tooling")
	send(m, "enter")
	if got := m.cursorLine().TaskID; got != idAB1 {
		t.Errorf("cursor on %q, want %q", got, idAB1)
	}
}

func TestCursorFollowsAReparent(t *testing.T) {
	specs := standardSpecs()
	specs[6].parent, specs[6].ord = idCJ5, "a"
	src := source(standardBoard(t), board(t, specs...))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idZZ1, "")
	send(m, "m")
	typeText(m, "cj5")
	send(m, "enter")
	if got := m.cursorLine().TaskID; got != idZZ1 {
		t.Errorf("cursor on %q, want %q", got, idZZ1)
	}
}

func TestFollowUnfoldsTheDestination(t *testing.T) {
	src := source(standardBoard(t), movedToTooling(t))
	m := sized(New(src, Options{}), 80, 14)
	m.fold("legacy:tooling", true)
	cursorTo(t, m, idAB1, "")
	send(m, "#", "ctrl+u")
	typeText(m, "tooling")
	send(m, "enter")
	if m.folded["legacy:tooling"] {
		t.Error("destination still folded")
	}
	if got := m.cursorLine().TaskID; got != idAB1 {
		t.Errorf("cursor on %q, want %q", got, idAB1)
	}
}

// A marked batch the cursor is not on: the cursor goes to the first moved task.
func TestFollowAMarkedBatchFromElsewhere(t *testing.T) {
	specs := standardSpecs()
	specs[6].parent, specs[6].ord = idCJ5, "a"
	src := source(standardBoard(t), board(t, specs...))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idZZ1, "")
	send(m, "space")
	cursorTo(t, m, idAD7, "")
	send(m, "m")
	typeText(m, "cj5")
	send(m, "enter")
	if got := m.cursorLine().TaskID; got != idZZ1 {
		t.Errorf("cursor on %q, want %q", got, idZZ1)
	}
}

// i7: in a marked batch that holds the cursor's task, the cursor stays on it.
func TestFollowKeepsTheCursorsOwnTaskInABatch(t *testing.T) {
	specs := standardSpecs()
	specs[0].cat, specs[0].ord = "tooling", "d"
	specs[6].cat, specs[6].ord = "tooling", "e"
	src := source(standardBoard(t), board(t, specs...))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAB1, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "#", "ctrl+u")
	typeText(m, "tooling")
	send(m, "enter")
	if got := m.cursorLine().TaskID; got != idZZ1 {
		t.Errorf("cursor on %q, want %q", got, idZZ1)
	}
}
