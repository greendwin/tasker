package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The rows of standardBoard: header, ab1, ad7, ae2, af9, header, cj5, header, zz1.

func markModel(t *testing.T) *Model {
	t.Helper()
	return sized(New(source(standardBoard(t)), Options{}), 80, 20)
}

// wantMarks checks the marks in tree order and the cursor's task, "" for a header.
func wantMarks(t *testing.T, m *Model, cursor string, want ...string) {
	t.Helper()
	var got []string
	for _, l := range m.lines {
		if m.marked[l.TaskID] {
			got = append(got, l.TaskID)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("marked %q, want %q", got, want)
	}
	if at := m.cursorLine().TaskID; at != cursor {
		t.Errorf("cursor on %q, want %q", at, cursor)
	}
}

func TestShiftArrowMarksTheRowItLeaves(t *testing.T) {
	t.Parallel()
	for _, keys := range [][2]string{{"shift+down", "shift+up"}, {"J", "K"}} {
		m := markModel(t)
		cursorTo(t, m, idAB1, "")
		send(m, keys[0])
		wantMarks(t, m, idAD7, idAB1)
		send(m, keys[0])
		wantMarks(t, m, idAE2, idAB1, idAD7)

		m = markModel(t)
		cursorTo(t, m, idAF9, "")
		send(m, keys[1], keys[1])
		wantMarks(t, m, idAD7, idAE2, idAF9)
	}
}

func TestShiftArrowMarksTheLastRowInPlace(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	cursorTo(t, m, idZZ1, "")
	send(m, "shift+down")
	wantMarks(t, m, idZZ1, idZZ1)
	send(m, "shift+down", "shift+down")
	wantMarks(t, m, idZZ1, idZZ1)
	send(m, "shift+up") // one key takes it back, however often the end was hit
	wantMarks(t, m, idZZ1)
	send(m, "shift+up")
	wantMarks(t, m, "", idZZ1)
}

func TestShiftArrowBackTakesBackTheLastStep(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	cursorTo(t, m, idAB1, "")
	send(m, "shift+down", "shift+down", "shift+down", "shift+up")
	wantMarks(t, m, idAE2, idAB1, idAD7)
	send(m, "shift+down")
	wantMarks(t, m, idAF9, idAB1, idAD7, idAE2)
	send(m, "shift+up", "shift+up", "shift+up")
	wantMarks(t, m, idAB1)
	send(m, "shift+up") // past the start it is a run the other way
	wantMarks(t, m, "", idAB1)
	send(m, "shift+down")
	wantMarks(t, m, idAB1)
}

func TestShiftArrowKeepsEarlierMarks(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idAB1, "")
	send(m, "shift+down", "shift+down")
	wantMarks(t, m, idAE2, idAB1, idAD7)
	send(m, "shift+up", "shift+up")
	wantMarks(t, m, idAB1, idAD7)
}

func TestAnotherKeyEndsTheRun(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	cursorTo(t, m, idAB1, "")
	send(m, "shift+down", "shift+down", "down", "up", "shift+up")
	wantMarks(t, m, idAD7, idAB1, idAD7, idAE2)
}

func TestShiftArrowPassesHeaders(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	cursorTo(t, m, idAF9, "")
	send(m, "shift+down", "shift+down")
	wantMarks(t, m, idCJ5, idAF9)
	send(m, "shift+up", "shift+up")
	wantMarks(t, m, idAF9)
}

func TestShiftArrowPassesDimmedRows(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	send(m, "/")
	typed(m, "logout")
	send(m, "enter", "home")
	for range m.lines {
		send(m, "shift+down")
	}
	wantMarks(t, m, idAF9, idAF9)
}

// The cursor is moved by a reload, not by a key.
func TestARunEndsWhenTheCursorIsMovedAway(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	cursorTo(t, m, idAB1, "")
	send(m, "shift+down", "shift+down")
	m.moveTo(m.lineOf(idCJ5))
	send(m, "shift+up")
	wantMarks(t, m, "", idAB1, idAD7, idCJ5)
}

func TestShiftArrowInTheFilterPrompt(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	send(m, "/")
	typed(m, "tokens")
	send(m, "shift+down")
	if m.mode != modeNormal || m.filter.text != "tokens" {
		t.Fatalf("mode %v, filter %q", m.mode, m.filter.text)
	}
	wantMarks(t, m, idAE2, idAD7)

	m = filterModel(t)
	send(m, "/", "J", "K")
	wantText(t, m, "JK")
}

func TestShiftArrowDoesNothingInMoveMode(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	cursorTo(t, m, idAD7, "")
	send(m, "m")
	gap := m.move.gap
	send(m, "shift+down", "shift+up", "shift+up")
	if m.mode != modeMove || m.move.gap != gap || len(m.marked) != 0 {
		t.Errorf("mode %v, gap %d, want %d, marks %v", m.mode, m.move.gap, gap, m.marked)
	}
}

// Some systems turn the wheel sideways while Shift is held.
func TestShiftWheelIsShiftArrow(t *testing.T) {
	t.Parallel()
	for _, b := range [][2]tea.MouseButton{{tea.MouseWheelDown, tea.MouseWheelUp}, {tea.MouseWheelRight, tea.MouseWheelLeft}} {
		for name, x := range map[string]int{"tree": 5, "panel": 60} {
			m := markModel(t)
			cursorTo(t, m, idAB1, "")
			send(m, "tab")
			wheelWith(m, tea.ModShift, x, 3, b[0], b[0])
			t.Log(name, b)
			wantMarks(t, m, idAE2, idAB1, idAD7)
			wheelWith(m, tea.ModShift, x, 3, b[1])
			wantMarks(t, m, idAD7, idAB1)
		}
	}
}

func TestShiftWheelEventsAtOnceAreOneNotch(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	at := time.Unix(1000, 0)
	m.now = func() time.Time { return at }
	cursorTo(t, m, idAB1, "")
	for range 3 {
		m.Update(tea.MouseWheelMsg{X: 5, Y: 3, Button: tea.MouseWheelDown, Mod: tea.ModShift})
	}
	wantMarks(t, m, idAD7, idAB1)
}

func TestShiftWheelInMoveModeIsThePlainWheel(t *testing.T) {
	t.Parallel()
	plain, shifted := markModel(t), markModel(t)
	for _, m := range []*Model{plain, shifted} {
		cursorTo(t, m, idAD7, "")
		send(m, "m")
	}
	start := plain.move.gap
	wheel(plain, 5, 5, tea.MouseWheelUp)
	wheelWith(shifted, tea.ModShift, 5, 5, tea.MouseWheelUp, tea.MouseWheelLeft)
	if shifted.move.gap != plain.move.gap || plain.move.gap == start {
		t.Errorf("gap %d with Shift, %d without, %d before", shifted.move.gap, plain.move.gap, start)
	}
}

// markAll marks the tasks with space and puts the cursor on at.
func markAll(t *testing.T, m *Model, at string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		cursorTo(t, m, id, "")
		send(m, "space")
	}
	cursorTo(t, m, at, "")
}

func TestShiftArrowFromAMarkedRowUnmarks(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	markAll(t, m, idAB1, idAB1, idAE2, idAF9) // not ad7: it stays unmarked
	send(m, "shift+down", "shift+down", "shift+down")
	wantMarks(t, m, idAF9, idAF9)

	m = markModel(t)
	markAll(t, m, idAF9, idAD7, idAE2, idAF9)
	send(m, "shift+up", "shift+up")
	wantMarks(t, m, idAD7, idAD7)
}

func TestShiftArrowBackMarksAgainWhatTheRunUnmarked(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	markAll(t, m, idAB1, idAB1, idAE2)
	send(m, "shift+down", "shift+down", "shift+down")
	wantMarks(t, m, idAF9)
	send(m, "shift+up")
	wantMarks(t, m, idAE2, idAE2)
	send(m, "shift+up") // ad7 had no mark to give back
	wantMarks(t, m, idAD7, idAE2)
	send(m, "shift+up")
	wantMarks(t, m, idAB1, idAB1, idAE2)
	if len(m.marked) != 2 {
		t.Errorf("marks %v, want two", m.marked)
	}
}

func TestShiftArrowUnmarksTheLastRowInPlace(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	markAll(t, m, idZZ1, idZZ1)
	send(m, "shift+down", "shift+down", "shift+down")
	wantMarks(t, m, idZZ1)
	send(m, "shift+up")
	wantMarks(t, m, idZZ1, idZZ1)
}

func TestAnotherKeyLetsTheNextRowDecide(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	cursorTo(t, m, idAB1, "")
	send(m, "shift+down", "shift+down", "up", "shift+up")
	wantMarks(t, m, idAB1, idAB1)
}

func TestTheFirstTaskAfterAHeaderDecides(t *testing.T) {
	t.Parallel()
	m := markModel(t)
	markAll(t, m, idAB1, idAB1, idAD7)
	send(m, "home", "shift+down", "shift+down", "shift+down")
	wantMarks(t, m, idAE2)
	send(m, "shift+up", "shift+up", "shift+up")
	wantMarks(t, m, "", idAB1, idAD7)
}

// A star left behind would still be acted on.
func TestShiftArrowUnmarksDimmedRows(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	send(m, "/")
	typed(m, "logout")
	send(m, "enter")
	for i, l := range m.lines {
		if l.TaskID != "" {
			m.moveTo(i)
			send(m, "space")
		}
	}
	if len(m.marked) < 2 {
		t.Fatalf("marks %v, want a dimmed row among them", m.marked)
	}
	send(m, "home")
	for range m.lines {
		send(m, "shift+down")
	}
	wantMarks(t, m, idAF9)
}

func TestShiftHintSaysWhetherTheRunUnmarks(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		marked []string
		keys   []string
		want   string
	}{
		"plain row":        {nil, nil, "J mark"},
		"marked row":       {[]string{idAB1}, nil, "J unmark"},
		"unmarking run":    {[]string{idAB1}, []string{"shift+down"}, "J unmark"},
		"marking run":      {[]string{idAD7}, []string{"shift+down"}, "J mark"},
		"marked, run over": {[]string{idAD7}, []string{"shift+down", "down", "up"}, "J unmark"},
	} {
		m := sized(New(source(standardBoard(t)), Options{}), 200, 30)
		markAll(t, m, idAB1, c.marked...)
		send(m, c.keys...)
		shiftDown(m)
		if got := statusLine(m); !strings.Contains(got, c.want+"  ") {
			t.Errorf("%s: status bar = %q, want %q", name, got, c.want)
		}
	}
}
