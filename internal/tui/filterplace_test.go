package tui

import (
	"fmt"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

func longID(i int) string { return fmt.Sprintf("%040x", 0xa000000+i) }

// longModel is a tree of 40 stories in an 11-row pane, every fifth of them in
// review and every second in progress or in review.
func longModel(t *testing.T) *Model {
	t.Helper()
	return sized(New(source(longBoard(t, -1)), Options{}), 60, 12)
}

// longBoard is longModel's board without the story gone.
func longBoard(t *testing.T, gone int) *task.Board {
	t.Helper()
	const ords = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	var specs []taskSpec
	for i := range 40 {
		st := task.StatusPending
		switch {
		case i%5 == 2:
			st = task.StatusInReview
		case i%2 == 0:
			st = task.StatusInProgress
		}
		if i != gone {
			specs = append(specs, taskSpec{id: longID(i), alias: fmt.Sprintf("t%d", i), title: fmt.Sprintf("Task %d", i),
				ord: ords[i+1 : i+2], status: st})
		}
	}
	return board(t, specs...)
}

func wantPlace(t *testing.T, m *Model, i, top int) {
	t.Helper()
	if got := m.cursorLine().TaskID; got != longID(i) || m.top != top {
		t.Errorf("cursor on %q at top %d, want task %d at top %d", m.cursorLine().Text, m.top, i, top)
	}
}

// goTo puts the cursor on task i, with the row above and below it on screen.
func goTo(t *testing.T, m *Model, i int) {
	t.Helper()
	cursorTo(t, m, longID(i), "")
	send(m, "down", "up")
}

func TestFilterFromFarDownShowsEveryMatch(t *testing.T) {
	t.Parallel()
	m := longModel(t)
	send(m, "G", "f4")
	wantPlace(t, m, 2, 0)
	send(m, "esc", "/")
	typed(m, "task 2")
	wantPlace(t, m, 2, 0)
}

func TestTreeNeverScrollsPastItsEnd(t *testing.T) {
	t.Parallel()
	m := longModel(t)
	send(m, "G")
	sized(m, 60, 31)
	wantPlace(t, m, 39, 10)
}

func TestEscReturnsToThePlaceBeforeTheFilter(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string][]string{
		"view":            {"f4", "down", "down", "esc"},
		"two views":       {"f4", "down", "f2", "G", "esc"},
		"text":            {"/", "3", "enter", "down", "esc"},
		"text, in prompt": {"/", "3", "esc"},
		"text edited":     {"/", "3", "enter", "down", "/", "backspace", "4", "enter", "esc"},
		"view and text":   {"f4", "down", "/", "3", "enter", "down", "esc"},
		"text and view":   {"/", "3", "enter", "f4", "down", "esc"},
	} {
		m := longModel(t)
		goTo(t, m, 23)
		top := m.top
		send(m, keys...)
		if m.filter.on() {
			t.Errorf("%s: the filter is still on", name)
		}
		t.Log(name)
		wantPlace(t, m, 23, top)
	}
}

func TestEscStaysWhenTheOldRowIsGone(t *testing.T) {
	t.Parallel()
	m := sized(New(source(longBoard(t, -1), longBoard(t, 23)), Options{}), 60, 12)
	goTo(t, m, 23)
	send(m, "f4", "down")
	m.Update(changedMsg{})
	at := m.cursorLine().TaskID
	send(m, "esc")
	if m.cursorLine().TaskID != at {
		t.Errorf("cursor on %q", m.cursorLine().Text)
	}
}

// Esc in a prompt over a view ends the text only, on the row the prompt opened on.
func TestEscInThePromptKeepsTheView(t *testing.T) {
	t.Parallel()
	m := longModel(t)
	goTo(t, m, 23)
	send(m, "f2", "G", "/", "3", "esc")
	wantBadge(t, m, "[ACTIVE]")
	last := m.lineOf(longID(38))
	if m.cursorLine().TaskID != longID(38) || m.top != last-10 {
		t.Errorf("cursor on %q at top %d", m.cursorLine().Text, m.top)
	}
}

func TestSameKeyShowsTheRowInTheWholeTree(t *testing.T) {
	t.Parallel()
	m := longModel(t)
	goTo(t, m, 5)
	send(m, "f4", "down", "down", "down", "down", "f4")
	wantBadge(t, m, "")
	wantPlace(t, m, 22, 17) // in the middle of the 11 rows
}

func TestViewsRememberTheirPlaces(t *testing.T) {
	t.Parallel()
	m := longModel(t)
	send(m, "f2", "G", "up")
	active, top := m.cursorLine().TaskID, m.top
	if top == 0 {
		t.Fatal("ACTIVE is to be longer than the pane")
	}
	send(m, "f4")
	cursorTo(t, m, longID(12), "")
	send(m, "f2")
	if m.cursorLine().TaskID != active || m.top != top {
		t.Errorf("ACTIVE on %q at top %d, want top %d", m.cursorLine().Text, m.top, top)
	}
	send(m, "esc", "G", "f4")
	wantPlace(t, m, 12, 0)
}

func TestViewOpensOnTheCurrentTask(t *testing.T) {
	t.Parallel()
	m := longModel(t)
	goTo(t, m, 27)
	send(m, "f4")
	wantPlace(t, m, 27, 0)
}

func TestViewForgetsARowThatLeft(t *testing.T) {
	t.Parallel()
	m := sized(New(source(longBoard(t, -1), longBoard(t, 12)), Options{}), 60, 12)
	send(m, "f4")
	cursorTo(t, m, longID(12), "")
	send(m, "esc")
	m.Update(changedMsg{})
	goTo(t, m, 23)
	send(m, "f4")
	wantPlace(t, m, 2, 0)
}

// c9: / and enter with the text it opened with leave the cursor where it is.
func TestEnterInAnUnchangedPromptKeepsThePlace(t *testing.T) {
	t.Parallel()
	for name, typing := range map[string][]string{
		"untouched":        nil,
		"typed and erased": {"x", "backspace"},
	} {
		for view, open := range map[string][]string{
			"view": {"f4"},
			"text": {"/", "t", "a", "s", "k", "enter"},
		} {
			t.Run(name+" in a "+view, func(t *testing.T) {
				t.Parallel()
				m := longModel(t)
				send(m, open...)
				send(m, "G", "up")
				at, top := m.cursorLine().TaskID, m.top
				send(m, "/")
				send(m, typing...)
				send(m, "enter")
				if got := m.cursorLine().TaskID; got != at || m.top != top {
					t.Errorf("cursor on %s at top %d, want %s at top %d", got, m.top, at, top)
				}
			})
		}
	}
}

// A key that moves the cursor leaves the filter prompt as enter does, and then
// moves from the match the cursor is on.
func TestMovingLeavesTheFilterPrompt(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"up", "down", "pgup", "pgdown", "ctrl+up", "ctrl+down"} {
		want := longModel(t)
		send(want, "/", "3", "enter", k)
		m := longModel(t)
		send(m, "/", "3", k)
		if m.mode != modeNormal || m.filter.text != "3" {
			t.Errorf("%s: mode %v, filter %q", k, m.mode, m.filter.text)
		}
		if got, want := m.cursorLine().Text, want.cursorLine().Text; got != want {
			t.Errorf("%s: cursor on %q, want %q", k, got, want)
		}
	}
}

func TestDownLeavesAnEmptyFilterPrompt(t *testing.T) {
	t.Parallel()
	m := longModel(t)
	goTo(t, m, 5)
	send(m, "/", "down")
	if m.mode != modeNormal || m.filter.on() || m.cursorLine().TaskID != longID(6) {
		t.Errorf("mode %v, filter on %v, cursor on %q", m.mode, m.filter.on(), m.cursorLine().Text)
	}
}

// With no match there is nowhere to go, and the text is still to be mended.
func TestDownStaysInTheFilterPromptWithoutAMatch(t *testing.T) {
	t.Parallel()
	m := longModel(t)
	send(m, "/")
	typed(m, "nothing like it")
	send(m, "down")
	if m.mode != modePrompt || m.prompt.line.String() != "nothing like it" {
		t.Errorf("mode %v", m.mode)
	}
}
