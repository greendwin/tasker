package tui

import (
	"errors"
	"strings"
	"testing"
)

func wantCalls(t *testing.T, src *fakeSource, want ...string) {
	t.Helper()
	if strings.Join(src.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls = %q, want %q", src.calls, want)
	}
}

func statusRow(m *Model) string {
	s := plainScreen(m)
	return strings.TrimRight(s[len(s)-1], " ")
}

func TestStatusKeysCallSetStatus(t *testing.T) {
	for key, status := range map[string]string{"s": "in-progress", "r": "in-review", "o": "pending", "x": "cancelled"} {
		src := source(standardBoard(t))
		m := sized(New(src, Options{}), 80, 12)
		if key == "r" {
			// ae2 is a parent, and only a task without subtasks goes to review.
			cursorTo(t, m, idAF9, "")
			send(m, key)
			wantCalls(t, src, "SetStatus "+idAF9+" "+status+" force=false")
			continue
		}
		cursorTo(t, m, idAE2, "")
		send(m, key)
		// ae2 has an open subtask, so x asks first; the others write at once.
		if key == "x" {
			send(m, "y")
			wantCalls(t, src, "SetStatus "+idAE2+" "+status+" force=true")
			continue
		}
		wantCalls(t, src, "SetStatus "+idAE2+" "+status+" force=false")
	}
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idZZ1, "")
	send(m, "d")
	// A close past the confirm gate always forces; zz1 has no subtasks, so
	// that changes nothing.
	wantCalls(t, src, "SetStatus "+idZZ1+" done force=true")
}

func TestStatusAppliesToTheMarkedSetInTreeOrder(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idZZ1, "")
	send(m, "space")
	cursorTo(t, m, idCJ5, "")
	send(m, "space", "s")
	wantCalls(t, src,
		"SetStatus "+idCJ5+" in-progress force=false",
		"SetStatus "+idZZ1+" in-progress force=false")
	if len(m.marked) != 0 {
		t.Errorf("marks kept: %v", m.marked)
	}
}

func TestDoneWithOpenSubtasksAsksOnce(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "d")
	wantCalls(t, src)
	if got := statusRow(m); got != "close 3 open subtasks too? y/n" {
		t.Errorf("status row = %q", got)
	}
	send(m, "n")
	wantCalls(t, src)
	if m.mode != modeNormal || len(m.marked) != 2 {
		t.Errorf("after n: mode %v, marks %v", m.mode, m.marked)
	}
	send(m, "d", "y")
	wantCalls(t, src,
		"SetStatus "+idAB1+" done force=true",
		"SetStatus "+idZZ1+" done force=true")
}

func TestOpenSubtasksThatAreTargetsDoNotCount(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAE2, "")
	send(m, "space")
	cursorTo(t, m, idAF9, "")
	send(m, "space", "x")
	if m.mode != modeNormal {
		t.Fatal("asked to confirm")
	}
	// Every open descendant is a target, so the batch closes them all: the
	// parent goes first and needs force, as tasker would refuse it otherwise.
	wantCalls(t, src,
		"SetStatus "+idAE2+" cancelled force=true",
		"SetStatus "+idAF9+" cancelled force=true")
	if strings.Contains(statusRow(m), "force") {
		t.Errorf("status row = %q", statusRow(m))
	}
}

func TestClosingAParentWithAllItsOpenSubtasksMarkedSucceeds(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "space")
	cursorTo(t, m, idAD7, "")
	send(m, "space", "space", "space", "d")
	if m.mode != modeNormal {
		t.Fatal("asked to confirm")
	}
	wantCalls(t, src,
		"SetStatus "+idAB1+" done force=true",
		"SetStatus "+idAD7+" done force=true",
		"SetStatus "+idAE2+" done force=true",
		"SetStatus "+idAF9+" done force=true")
	if len(m.marked) != 0 {
		t.Errorf("marks kept: %v", m.marked)
	}
}

func TestNonClosingStatusNeverForces(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAE2, "")
	send(m, "space", "space", "o")
	wantCalls(t, src,
		"SetStatus "+idAE2+" pending force=false",
		"SetStatus "+idAF9+" pending force=false")
}

func TestConfirmSwallowsOtherKeys(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "d")
	if m.mode != modeConfirm {
		t.Fatal("no confirm")
	}
	if cmd := send(m, "q"); cmd != nil {
		t.Error("q quit from the confirm")
	}
	wantCalls(t, src)
	if m.mode != modeNormal {
		t.Error("q did not cancel")
	}
}

func TestConfirmRowFitsTheWidth(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 12, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "d")
	if w := len([]rune(statusRow(m))); w > 12 {
		t.Errorf("status row is %d wide", w)
	}
}

func TestStatusOnAHeaderWithNoMarksDoesNothing(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, "", "legacy:backend")
	send(m, "s", "d", "x", "r", "o")
	wantCalls(t, src)
	if m.mode != modeNormal {
		t.Error("confirm opened on a header")
	}
}

func TestBatchFailureStopsShowsTheErrorAndKeepsMarks(t *testing.T) {
	first := standardSpecs()
	for i := range first {
		if first[i].id == idCJ5 {
			first[i].status = 1 // in-progress after the first write
		}
	}
	src := source(standardBoard(t), board(t, first...))
	src.writeErr, src.failAfter = errors.New("tasker: disk full"), 1
	m := sized(New(src, Options{Color: true}), 80, 12)
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "s")
	if len(src.calls) != 2 {
		t.Fatalf("calls = %q", src.calls)
	}
	if row := plainScreen(m); !strings.Contains(row[len(row)-1], "disk full") || strings.Contains(row[len(row)-1], "tasker:") {
		t.Errorf("status row = %q", row[len(row)-1])
	}
	if !strings.Contains(m.screen(), m.styles().Warn("disk full")) {
		t.Error("error not in warn style")
	}
	if !m.marked[idCJ5] || !m.marked[idZZ1] {
		t.Errorf("marks = %v", m.marked)
	}
	if m.src.Board() != src.boards[0] || m.src.Board().Tasks[idCJ5].Status == 0 {
		t.Error("tree did not pick up the first write")
	}
}

// p4: the review key refuses a task with subtasks, and a batch holding one.
func TestReviewKeyRefusesAParent(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "r")
	wantCalls(t, src)
	if m.msg != "ab1 has subtasks; only a task without subtasks goes to review" || !m.msgWarn {
		t.Errorf("status = %q warn=%t", m.msg, m.msgWarn)
	}

	src = source(standardBoard(t))
	m = sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idAB1, "")
	send(m, "space", "r")
	wantCalls(t, src)
	if len(m.marked) != 2 {
		t.Errorf("marks = %v", m.marked)
	}
}

// t3: the refusal names the task as every other screen does, through
// render.Ref, so an alias another client wrote cannot reach the terminal
// with its control characters.
func TestReviewRefusalStripsControlCharacters(t *testing.T) {
	specs := standardSpecs()
	specs[0].alias = "a\x1b[31mb"
	src := source(boardWithRepairs(specs...))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "r")
	wantCalls(t, src)
	if m.msg != "a[31mb has subtasks; only a task without subtasks goes to review" {
		t.Errorf("status = %q", m.msg)
	}
}
