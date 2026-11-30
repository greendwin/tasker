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
	wantCalls(t, src, "SetStatus "+idZZ1+" done force=false")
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
	wantCalls(t, src,
		"SetStatus "+idAE2+" cancelled force=false",
		"SetStatus "+idAF9+" cancelled force=false")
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
	cursorTo(t, m, "", "backend")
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
