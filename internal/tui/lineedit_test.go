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
	if got := ansi.Strip(e.view(10)); got != s[:9]+"…" {
		t.Errorf("cursor at 0: %q", got)
	}
	e.pos = len(s)
	if got := ansi.Strip(e.view(10)); got != "…"+s[len(s)-8:]+" " {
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

// In a long title the window scrolls only when the cursor leaves it, so text
// on both sides of a mid-title cursor stays in view, with a mark at each cut
// edge.
func TestLineEditViewScrollsOnlyWhenTheCursorLeaves(t *testing.T) {
	s := strings.Repeat("abcdefghij", 6)
	e := newLineEdit(s)
	e.view(20)
	for e.pos > 30 {
		e.key("left")
		e.view(20)
	}
	got := ansi.Strip(e.view(20))
	if !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "…") || ansi.StringWidth(got) != 20 {
		t.Fatalf("cursor at 30: %q", got)
	}
	if want := "…" + s[30:48] + "…"; got != want {
		t.Errorf("cursor at 30 = %q, want %q: the text after the cursor in view", got, want)
	}
	// Moving within the window does not scroll it, so text shows on both
	// sides of the cursor.
	off := e.off
	e.key("right")
	e.key("right")
	view := e.view(20)
	if e.off != off {
		t.Errorf("off moved %d -> %d while the cursor stayed in view", off, e.off)
	}
	if at := strings.Index(view, reverseOn); at <= len("…") || !strings.HasSuffix(ansi.Strip(view), s[33:48]+"…") {
		t.Errorf("cursor at 32: %q", ansi.Strip(view))
	}
	// Home shows the start with no left mark; a short text shows no mark.
	e.key("home")
	if got := ansi.Strip(e.view(20)); !strings.HasPrefix(got, s[:19]) {
		t.Errorf("home: %q", got)
	}
	short := newLineEdit("abc")
	if got := ansi.Strip(short.view(20)); got != "abc " {
		t.Errorf("short: %q", got)
	}
	// Text cut away by ctrl+k pulls the window back.
	e.key("end")
	e.view(20)
	for range 25 {
		e.key("left")
	}
	e.key("ctrl+k")
	if got := ansi.Strip(e.view(20)); !strings.HasSuffix(got, s[len(s)-25-18:len(s)-25]+" ") {
		t.Errorf("after ctrl+k: %q", got)
	}
}

// A wide rune under the cursor with text cut on both sides still draws, at
// every width, and never wider than asked.
func TestLineEditViewWideRuneNarrowWidths(t *testing.T) {
	for w := 1; w <= 6; w++ {
		e := newLineEdit("abcd世efgh")
		e.pos = 4
		got := e.view(w)
		if ansi.StringWidth(got) > w {
			t.Errorf("w %d: width %d (%q)", w, ansi.StringWidth(got), got)
		}
		if w >= 2 && !strings.Contains(got, reverseOn+"世") {
			t.Errorf("w %d: no cursor cell in %q", w, got)
		}
	}
}
