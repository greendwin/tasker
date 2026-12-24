package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestKeyWindowItemsFollowTheTable(t *testing.T) {
	t.Parallel()
	var want [][2]string
	for gi := range groupNames {
		for _, b := range keyTable() {
			if int(b.group) == gi {
				want = append(want, [2]string{b.show, b.help})
			}
		}
	}
	got := keyWindowItems()
	if len(got) != len(keyTable()) || len(got) != len(want) {
		t.Fatalf("%d items, %d bindings", len(got), len(keyTable()))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// onScreen fails for each item whose show and help are not on one window row,
// and for each group heading that is missing.
func onScreen(t *testing.T, m *Model) {
	t.Helper()
	screen := strings.Join(plainScreen(m), "\n")
	for _, g := range groupNames {
		if !strings.Contains(screen, g) {
			t.Errorf("window lacks group %q", g)
		}
	}
	for _, it := range keyWindowItems() {
		if !strings.Contains(screen, it[0]+" "+it[1]) {
			t.Errorf("window lacks %q", it[0]+" "+it[1])
		}
	}
}

func TestKeyWindowShowsEveryKeyAt80x24(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {120, 60}} {
		m := sized(New(source(standardBoard(t)), Options{}), size[0], size[1])
		send(m, "?")
		onScreen(t, m)
		if strings.Contains(strings.Join(plainScreen(m), "\n"), keyWindowMore) {
			t.Errorf("%v: window says it is cut", size)
		}
	}
}

func TestKeyWindowSaysWhenCut(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	send(m, "?")
	s := plainScreen(m)
	all := strings.Join(s, "\n")
	if !strings.Contains(all, keyWindowMore) || !strings.Contains(all, keyWindowClose) {
		t.Errorf("cut window lacks its marker or close line:\n%s", all)
	}
	if len(s) > 12 {
		t.Errorf("%d lines", len(s))
	}
}

func TestKeyWindowStatusBar(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 24)
	send(m, "?")
	if got := statusLine(m); !strings.HasPrefix(got, keysHints) {
		t.Errorf("status bar = %q", got)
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
	for _, want := range []string{"keys", "J K", "move down / up in the list", "start / back", "marking and moving", "esc / ? / q close"} {
		if !strings.Contains(s, want) {
			t.Errorf("window lacks %q", want)
		}
	}
}

// ctrl+c quits from the key window, as it does everywhere else.
func TestKeyWindowCtrlCQuits(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 120, 60)
	send(m, "?")
	cmd := send(m, "ctrl+c")
	if cmd == nil {
		t.Fatal("ctrl+c with the window open returned no command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("ctrl+c returned %T, want tea.QuitMsg", cmd())
	}
}
