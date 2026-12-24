package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestKeyWindowListsTheTable(t *testing.T) {
	t.Parallel()
	if got, want := len(keyWindowItems()), len(keyTable()); got != want {
		t.Fatalf("%d items for %d bindings", got, want)
	}
	m := sized(New(source(standardBoard(t)), Options{}), 120, 60)
	send(m, "?")
	screen := strings.Join(plainScreen(m), "\n")
	for _, it := range keyWindowItems() {
		for _, s := range it {
			if !strings.Contains(screen, s) {
				t.Errorf("window lacks %q", s)
			}
		}
	}
	for _, g := range groupNames {
		if !strings.Contains(screen, g) {
			t.Errorf("window lacks group %q", g)
		}
	}
}

func TestKeyWindowCloses(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 120, 60)
	cur := m.cursor
	for _, k := range []string{"esc", "?", "q"} {
		send(m, "?", "j")
		if m.mode != modeKeys || m.cursor != cur {
			t.Fatalf("%s: mode %v cursor %d, want the window open at %d", k, m.mode, m.cursor, cur)
		}
		if cmd := send(m, k); cmd != nil || m.mode != modeNormal {
			t.Errorf("%s: mode %v cmd %v, want the window closed", k, m.mode, cmd)
		}
	}
}

func TestKeyWindowOnTinyTerminal(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 20, 5)
	send(m, "?")
	for _, l := range plainScreen(m) {
		if w := ansi.StringWidth(l); w > 20 {
			t.Errorf("line %q is %d cells", l, w)
		}
	}
}

func TestKeyWindowShape(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 30)
	send(m, "?")
	s := strings.Join(plainScreen(m), "\n")
	t.Log("\n" + s)
	for _, want := range []string{"keys", "J K", "move down / up in the list", "start / back", keyWindowClose} {
		if !strings.Contains(s, want) {
			t.Errorf("window lacks %q", want)
		}
	}
}
