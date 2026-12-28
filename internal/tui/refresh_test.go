package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/task"
)

func watched(boards ...*task.Board) *fakeSource {
	s := source(boards...)
	s.ch = make(chan struct{}, 1)
	return s
}

func statusLine(m *Model) string {
	s := plainScreen(m)
	return strings.TrimPrefix(s[len(s)-1], gutterPlain)
}

func TestInitWaitsOnTheChangeSignal(t *testing.T) {
	src := watched(standardBoard(t))
	cmd := New(src, Options{}).Init()
	if cmd == nil {
		t.Fatal("Init returned nil with a change channel")
	}
	src.ch <- struct{}{}
	if _, ok := cmd().(changedMsg); !ok {
		t.Error("the command did not return changedMsg")
	}
	if New(source(standardBoard(t)), Options{}).Init() != nil {
		t.Error("Init with a nil channel is not nil")
	}
}

func TestAChangeReloadsAndRearms(t *testing.T) {
	specs := standardSpecs()
	next := board(t, append(specs, taskSpec{id: "8new000000000000000000000000000000000new", alias: "nw1", title: "Fresh story", ord: "d"})...)
	src := watched(board(t, specs...), next)
	m := sized(New(src, Options{}), 80, 14)
	_, cmd := m.Update(changedMsg{})
	if src.reloads != 1 {
		t.Errorf("Reload called %d times, want 1", src.reloads)
	}
	if !strings.Contains(strings.Join(plainScreen(m), "\n"), "Fresh story") {
		t.Error("the new story is not shown")
	}
	if cmd == nil {
		t.Error("no command to wait again")
	}
}

func TestCursorFollowsItsTaskAcrossAReload(t *testing.T) {
	specs := standardSpecs()
	swapped := standardSpecs()
	swapped[2].ord, swapped[3].ord = "c", "b" // ae2 before ad7
	src := watched(board(t, specs...), board(t, swapped...))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAE2, "")
	before := m.cursor
	m.Update(changedMsg{})
	if m.cursorLine().TaskID != idAE2 {
		t.Errorf("cursor on %q, want ae2", m.cursorLine().TaskID)
	}
	if m.cursor == before {
		t.Error("fixture did not move ae2")
	}
}

func TestCursorStaysNearWhenItsTaskDisappears(t *testing.T) {
	specs := standardSpecs()
	gone := slices.Delete(standardSpecs(), 2, 3) // ad7, deleted: a closed task would keep its row
	src := watched(board(t, specs...), board(t, gone...))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	i := m.cursor
	m.Update(changedMsg{})
	if m.cursor != i {
		t.Errorf("cursor at %d, want %d", m.cursor, i)
	}
	if m.cursorLine().TaskID != idAE2 {
		t.Errorf("cursor on %q, want ae2 (the line that took ad7's place)", m.cursorLine().TaskID)
	}

	// The last line disappearing clamps to the new last line.
	src = watched(board(t, specs...), board(t, specs[:6]...))
	m = sized(New(src, Options{}), 80, 14)
	send(m, "end")
	m.Update(changedMsg{})
	if m.cursor != len(m.lines)-1 || m.cursor == 0 {
		t.Errorf("cursor at %d of %d lines", m.cursor, len(m.lines))
	}
}

func TestFoldsAndPanelSurviveAReload(t *testing.T) {
	src := watched(standardBoard(t), standardBoard(t))
	m := sized(New(src, Options{}), 100, 20)
	cursorTo(t, m, "", "legacy:tooling")
	send(m, "left")
	cursorTo(t, m, idAD7, "")
	send(m, "tab")
	m.Update(changedMsg{})
	if !m.folded["legacy:tooling"] || !m.detail || m.cursorLine().TaskID != idAD7 {
		t.Errorf("after reload: folded %v, detail %v, cursor %q", m.folded, m.detail, m.cursorLine().TaskID)
	}
	if !strings.Contains(m.screen(), "▸ tooling") {
		t.Error("tooling header not folded on screen")
	}
}

func TestReloadErrorShowsAndKeepsTheBoard(t *testing.T) {
	specs := standardSpecs()
	next := board(t, append(specs, taskSpec{id: "8new000000000000000000000000000000000new", alias: "nw1", title: "Fresh story", ord: "d"})...)
	src := watched(board(t, specs...), next)
	src.err = errors.New("tasker: disk on fire")
	m := sized(New(src, Options{}), 80, 14)
	_, cmd := m.Update(changedMsg{})
	if cmd == nil {
		t.Error("no command to wait again after a failure")
	}
	if !shows(m, "ad7") {
		t.Error("the old rows are gone")
	}
	if s := strings.TrimRight(statusLine(m), " "); !strings.HasSuffix(s, "reload failed: disk on fire") {
		t.Errorf("status bar = %q", s)
	}
	src.err = nil
	m.Update(changedMsg{})
	if strings.Contains(statusLine(m), "reload failed") {
		t.Error("a successful reload left the error")
	}
	if !shows(m, "nw1") {
		t.Error("the successful reload is not shown")
	}
}

func TestRepairsCountShowsInTheStatusBar(t *testing.T) {
	missing := "9999999000000000000000000000000000000999"
	b := boardWithRepairs(
		taskSpec{id: idAB1, alias: "ab1", title: "A", ord: "a", parent: missing},
		taskSpec{id: idAC3, alias: "ac3", title: "B", ord: "b", parent: missing},
	)
	if len(b.Repairs) != 2 {
		t.Fatalf("fixture has %d repairs, want 2", len(b.Repairs))
	}
	m := sized(New(source(b), Options{}), 80, 10)
	if s := strings.TrimRight(statusLine(m), " "); !strings.HasSuffix(s, "2 repaired for display") {
		t.Errorf("status bar = %q", s)
	}
}

func TestStatusBarNeverExceedsTheWidth(t *testing.T) {
	src := watched(standardBoard(t))
	src.err = errors.New("tasker: a very long and detailed failure message")
	for _, color := range []bool{false, true} {
		for _, w := range []int{1, 5, 20, 45, 80} {
			m := sized(New(src, Options{Color: color}), w, 10)
			m.Update(changedMsg{})
			lines := strings.Split(m.screen(), "\n")
			if got := ansi.StringWidth(lines[len(lines)-1]); got > w {
				t.Errorf("color %v width %d: status bar %d wide", color, w, got)
			}
		}
	}
}
