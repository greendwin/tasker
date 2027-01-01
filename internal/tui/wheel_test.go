package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// wheel turns the wheel by one notch per button, with the pointer at x, y. The
// notches are far enough apart to count one by one.
func wheel(m *Model, x, y int, buttons ...tea.MouseButton) { wheelWith(m, 0, x, y, buttons...) }

// wheelWith is wheel with modifier keys held.
func wheelWith(m *Model, mod tea.KeyMod, x, y int, buttons ...tea.MouseButton) {
	at := m.now()
	m.now = func() time.Time { return at }
	for _, b := range buttons {
		at = at.Add(wheelBurst)
		m.Update(tea.MouseWheelMsg{X: x, Y: y, Button: b, Mod: mod})
	}
}

// Without the mouse, terminals send three arrow keys for a notch.
func TestTheTerminalIsAskedForTheWheel(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string][]string{"tree": nil, "prompt": {"/"}, "move mode": {"m"}, "key window": {"?"}} {
		m := sized(New(source(standardBoard(t)), Options{}), 80, 14)
		send(m, keys...)
		if got := m.View().MouseMode; got != tea.MouseModeCellMotion {
			t.Errorf("%s: mouse mode %v, want cell motion", name, got)
		}
	}
}

func TestWheelMovesTheCursorOneLine(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	from := m.cursor
	wheel(m, 5, 5, tea.MouseWheelDown)
	if m.cursor != from+1 {
		t.Errorf("down: cursor %d, want %d", m.cursor, from+1)
	}
	wheel(m, 5, 5, tea.MouseWheelUp, tea.MouseWheelUp)
	if m.cursor != from-1 {
		t.Errorf("up twice: cursor %d, want %d", m.cursor, from-1)
	}
	wheel(m, 5, 5, tea.MouseWheelLeft, tea.MouseWheelRight)
	if m.cursor != from-1 {
		t.Errorf("sideways: cursor %d, want %d", m.cursor, from-1)
	}
}

// Some terminals send three events at once for one notch.
func TestWheelEventsAtOnceAreOneNotch(t *testing.T) {
	t.Parallel()
	specs := standardSpecs()
	specs[2].desc = strings.TrimSpace(strings.Repeat("line\n", 60))
	m := sized(New(source(board(t, specs...)), Options{}), 80, 14)
	at := time.Unix(1000, 0)
	m.now = func() time.Time { return at }
	cursorTo(t, m, idAD7, "")
	from := m.cursor
	turn := func(x int, b tea.MouseButton) {
		for range 3 {
			m.Update(tea.MouseWheelMsg{X: x, Y: 3, Button: b})
			at = at.Add(time.Millisecond)
		}
	}
	turn(5, tea.MouseWheelDown)
	if m.cursor != from+1 {
		t.Errorf("one notch: cursor %d, want %d", m.cursor, from+1)
	}
	turn(5, tea.MouseWheelUp) // the other way counts at once
	if m.cursor != from {
		t.Errorf("one notch back: cursor %d, want %d", m.cursor, from)
	}
	at = at.Add(wheelBurst)
	turn(5, tea.MouseWheelUp)
	if m.cursor != from-1 {
		t.Errorf("the next notch: cursor %d, want %d", m.cursor, from-1)
	}
	cursorTo(t, m, idAD7, "")
	send(m, "tab")
	turn(48, tea.MouseWheelDown)
	if m.detailTop != panelNotch {
		t.Errorf("over the panel: detailTop %d, want %d", m.detailTop, panelNotch)
	}
}

func TestWheelScrollsThePanelUnderThePointer(t *testing.T) {
	t.Parallel()
	specs := standardSpecs()
	specs[2].desc = strings.TrimSpace(strings.Repeat("line\n", 60))
	for name, c := range map[string]struct{ width, tree, panel int }{
		// The separator starts at column 45 of 80.
		"beside the tree": {width: 80, tree: 47, panel: 48},
		"whole window":    {width: 50, tree: -1, panel: 0},
	} {
		m := sized(New(source(board(t, specs...)), Options{}), c.width, 10)
		cursorTo(t, m, idAD7, "")
		send(m, "tab")
		from := m.cursor
		wheel(m, c.panel, 3, tea.MouseWheelDown, tea.MouseWheelDown, tea.MouseWheelUp)
		if m.detailTop != panelNotch || m.cursor != from {
			t.Errorf("%s: over the panel: detailTop %d, cursor %d, want %d, %d", name, m.detailTop, m.cursor, panelNotch, from)
		}
		if c.tree < 0 {
			continue
		}
		wheel(m, c.tree, 3, tea.MouseWheelDown)
		if m.cursor != from+1 {
			t.Errorf("%s: over the tree: cursor %d, want %d", name, m.cursor, from+1)
		}
	}
}

func TestWheelMovesThePlaceholder(t *testing.T) {
	t.Parallel()
	byKey, byWheel := moverAt(t, source(standardBoard(t))), moverAt(t, source(standardBoard(t)))
	for _, m := range []*Model{byKey, byWheel} {
		if m.mode != modeMove {
			send(m, "m")
		}
	}
	start := byKey.move.gap
	send(byKey, "up")
	wheel(byWheel, 5, 5, tea.MouseWheelUp)
	if byWheel.move.gap != byKey.move.gap || byKey.move.gap == start {
		t.Errorf("gap %d by the wheel, %d by the key, %d before", byWheel.move.gap, byKey.move.gap, start)
	}
}

// With ctrl the wheel jumps between categories wherever the pointer is.
func TestCtrlWheelIsCtrlArrow(t *testing.T) {
	t.Parallel()
	build := func() *Model {
		specs := standardSpecs()
		specs[2].desc = strings.TrimSpace(strings.Repeat("line\n", 60))
		m := sized(New(source(board(t, specs...)), Options{}), 80, 14)
		cursorTo(t, m, idAD7, "")
		send(m, "tab")
		return m
	}
	for name, x := range map[string]int{"tree": 5, "panel": 60} {
		byKey, byWheel := build(), build()
		for i, c := range []struct {
			key    string
			button tea.MouseButton
		}{
			{"ctrl+down", tea.MouseWheelDown}, {"ctrl+down", tea.MouseWheelDown}, {"ctrl+down", tea.MouseWheelDown}, {"ctrl+up", tea.MouseWheelUp},
		} {
			from := byWheel.cursor
			send(byKey, c.key)
			wheelWith(byWheel, tea.ModCtrl, x, 3, c.button)
			if byWheel.cursor != byKey.cursor || byWheel.detailTop != 0 {
				t.Errorf("%s: turn %d: cursor %d by the wheel, %d by the key, detailTop %d", name, i, byWheel.cursor, byKey.cursor, byWheel.detailTop)
			}
			if i == 0 && byWheel.cursor == from {
				t.Errorf("%s: nothing moved", name)
			}
		}
	}
}

func TestCtrlWheelEventsAtOnceAreOneNotch(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 14)
	at := time.Unix(1000, 0)
	m.now = func() time.Time { return at }
	send(m, "g")
	for range 3 {
		m.Update(tea.MouseWheelMsg{X: 5, Y: 3, Button: tea.MouseWheelDown, Mod: tea.ModCtrl})
	}
	if l := m.cursorLine(); l.Cat != "legacy:tooling" || l.TaskID != "" {
		t.Errorf("cursor on %+v, want the next header", l)
	}
}

// Where a text, a question or the key window has the keys, the wheel does
// nothing: it must not answer, dismiss or scroll behind them.
func TestWheelIsIgnoredElsewhere(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		key  string
		mode mode
	}{
		"question":   {"d", modeConfirm},
		"prompt":     {"L", modePrompt},
		"title edit": {"enter", modeEdit},
		"key window": {"?", modeKeys},
	} {
		m, src, _ := questionModel(t, Options{})
		send(m, c.key)
		if m.mode != c.mode {
			t.Fatalf("%s: mode %v after %s", name, m.mode, c.key)
		}
		cursor, before := m.cursor, m.screen()
		wheel(m, 5, 5, tea.MouseWheelDown, tea.MouseWheelUp, tea.MouseWheelUp)
		if m.mode != c.mode || m.cursor != cursor || m.screen() != before {
			t.Errorf("%s: the wheel changed something:\n%s", name, m.screen())
		}
		wantCalls(t, src)
	}
}

func TestClicksDoNothing(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 14)
	before := m.screen()
	m.Update(tea.MouseClickMsg{X: 5, Y: 5, Button: tea.MouseLeft})
	m.Update(tea.MouseReleaseMsg{X: 5, Y: 5, Button: tea.MouseLeft})
	if m.screen() != before {
		t.Errorf("a click changed the screen:\n%s", m.screen())
	}
}
