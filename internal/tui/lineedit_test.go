package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestLineEditKeys(t *testing.T) {
	const s = "hello big world"
	end := len([]rune(s))
	for _, c := range []struct {
		name    string
		pos     int
		keys    []string
		insert  string
		text    string
		wantPos int
	}{
		{"insert", end, []string{"home", "right", "right"}, "X", "heXllo big world", 3},
		{"alt+b", end, []string{"alt+b"}, "", s, 10},
		{"alt+f", 0, []string{"alt+f"}, "", s, 5},
		{"alt+f over spaces", 5, []string{"alt+f"}, "", s, 9},
		{"ctrl+w", end, []string{"ctrl+w"}, "", "hello big ", 10},
		{"ctrl+k", 5, []string{"ctrl+k"}, "", "hello", 5},
		{"ctrl+u", 5, []string{"ctrl+u"}, "", "", 0},
		{"delete", 0, []string{"delete"}, "", "ello big world", 0},
		{"backspace at 0", 0, []string{"backspace"}, "", s, 0},
		{"backspace", end, []string{"backspace"}, "", "hello big worl", end - 1},
		{"ctrl+a", end, []string{"ctrl+a"}, "", s, 0},
		{"end", 0, []string{"end"}, "", s, end},
		{"left at 0", 0, []string{"left"}, "", s, 0},
		{"right at end", end, []string{"right"}, "", s, end},
	} {
		e := newLineEdit(s)
		e.pos = c.pos
		for _, k := range c.keys {
			if !e.key(k) {
				t.Errorf("%s: key %q not an editing key", c.name, k)
			}
		}
		if c.insert != "" {
			e.insert(c.insert)
		}
		if e.String() != c.text || e.pos != c.wantPos {
			t.Errorf("%s: %q pos %d, want %q pos %d", c.name, e.String(), e.pos, c.text, c.wantPos)
		}
	}
	e := newLineEdit("x")
	if e.key("q") {
		t.Error("q taken as an editing key")
	}
}

func TestLineEditPasteFlattens(t *testing.T) {
	e := newLineEdit("z")
	e.pos = 0
	e.insert("a\nb\tc")
	if e.String() != "a b cz" || e.pos != 5 {
		t.Errorf("%q pos %d", e.String(), e.pos)
	}
}

func TestLineEditViewKeepsCursorVisible(t *testing.T) {
	s := strings.Repeat("abcdefghij", 4)
	e := newLineEdit(s)
	e.pos = 0
	if got := ansi.Strip(e.view(10)); got != s[:10] {
		t.Errorf("cursor at 0: %q", got)
	}
	e.pos = len(s)
	if got := ansi.Strip(e.view(10)); got != s[len(s)-9:]+" " {
		t.Errorf("cursor at end: %q", got)
	}
	for p := 0; p <= len(s); p++ {
		e.pos = p
		if w := ansi.StringWidth(e.view(10)); w > 10 {
			t.Errorf("pos %d: width %d", p, w)
		}
		if !strings.Contains(e.view(10), reverseOn) {
			t.Errorf("pos %d: no cursor cell", p)
		}
	}
	wide := newLineEdit("漢字漢字漢字")
	for p := 0; p <= 6; p++ {
		wide.pos = p
		if w := ansi.StringWidth(wide.view(5)); w > 5 {
			t.Errorf("wide pos %d: width %d (%q)", p, w, wide.view(5))
		}
		if !strings.Contains(wide.view(5), reverseOn) {
			t.Errorf("wide pos %d: no cursor cell", p)
		}
	}
}

func TestPromptUsesLineEditor(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "c")
	typeText(m, "ac")
	send(m, "left", "b", "enter")
	wantCalls(t, src, `Create "abc" parent="" cat="legacy:backend" desc=""`)
}

func TestPromptPasteAtCursor(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "c")
	typeText(m, "ad")
	send(m, "left")
	m.Update(tea.PasteMsg{Content: "bc"})
	send(m, "enter")
	wantCalls(t, src, `Create "abcd" parent="" cat="legacy:backend" desc=""`)
}
