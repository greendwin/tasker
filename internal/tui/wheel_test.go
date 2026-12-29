package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// wheel turns the wheel by one notch per button, with the pointer at x, y.
func wheel(m *Model, x, y int, buttons ...tea.MouseButton) {
	for _, b := range buttons {
		m.Update(tea.MouseWheelMsg{X: x, Y: y, Button: b})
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
