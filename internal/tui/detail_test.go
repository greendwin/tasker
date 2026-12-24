package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
)

// treePart is everything on a screen line before the separator.
func sepColumn(l string) int {
	i := strings.Index(l, " │ ")
	if i < 0 {
		return -1
	}
	return ansi.StringWidth(l[:i])
}

func TestTabTogglesThePanelBesideTheTree(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 100, 20)
	cursorTo(t, m, idAD7, "")
	send(m, "tab")
	screen := plainScreen(m)
	for i, l := range screen[:19] {
		if c := sepColumn(l); c != 57 {
			t.Errorf("line %d: separator at column %d, want 57: %q", i, c, l)
		}
	}
	if !strings.Contains(strings.Join(screen, "\n"), "Sign with RS256 and rotate keys.") {
		t.Errorf("panel lacks ad7's description:\n%s", strings.Join(screen, "\n"))
	}
	send(m, "tab")
	if strings.Contains(m.screen(), " │ ") {
		t.Error("tab again: panel still shown")
	}
}

func TestEnterNoLongerOpensDetail(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 100, 20)
	cursorTo(t, m, idAD7, "")
	send(m, "enter")
	if m.mode != modeEdit {
		t.Errorf("enter left mode %v, want modeEdit", m.mode)
	}
	send(m, "esc")
	if m.detail {
		t.Error("enter opened the details")
	}
	send(m, "tab")
	if !m.detail {
		t.Error("tab did not open the details")
	}
}

// panelText is the right-hand side of each tree line.
func panelText(m *Model) string {
	var out []string
	for _, l := range plainScreen(m) {
		if i := strings.Index(l, " │ "); i >= 0 {
			out = append(out, strings.TrimRight(l[i+len(" │ "):], " "))
		}
	}
	return strings.Join(out, "\n")
}

func TestPanelFollowsTheCursor(t *testing.T) {
	b := standardBoard(t)
	m := sized(New(source(b), Options{}), 100, 20)
	cursorTo(t, m, idAD7, "")
	send(m, "tab", "down")
	want := strings.SplitN(render.Detail(b, b.Tasks[idAE2], render.Options{}), "\n", 2)[0]
	if got := strings.SplitN(panelText(m), "\n", 2)[0]; got != want {
		t.Errorf("panel line 0 = %q, want %q", got, want)
	}
}

func TestPanelOnAHeaderShowsTheHeaderLine(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 100, 20)
	send(m, "tab")
	cursorTo(t, m, "", "legacy:tooling")
	if got := strings.SplitN(panelText(m), "\n", 2)[0]; !strings.HasPrefix(got, "▾ tooling") {
		t.Errorf("panel line 0 = %q, want the tooling header", got)
	}
}

func TestNarrowWindowPanelReplacesTheTree(t *testing.T) {
	b := standardBoard(t)
	m := sized(New(source(b), Options{}), 50, 20)
	cursorTo(t, m, idAD7, "")
	send(m, "tab")
	if strings.Contains(m.screen(), " │ ") {
		t.Error("narrow window shows a separator")
	}
	screen := plainScreen(m)
	want := strings.SplitN(render.Detail(b, b.Tasks[idAD7], render.Options{}), "\n", 2)[0]
	if got := strings.TrimRight(screen[0], " "); got != want {
		t.Errorf("line 0 = %q, want %q", got, want)
	}
	if strings.Contains(strings.Join(screen, "\n"), "cj5:") {
		t.Error("tree rows shown beside a full-width panel")
	}
}

func TestPanelWrapsToItsWidth(t *testing.T) {
	words := strings.Fields(strings.Repeat("alpha bravo charlie delta echo foxtrot golf hotel india juliet ", 5))
	specs := standardSpecs()
	specs[2].desc = strings.Join(words, " ")
	m := sized(New(source(board(t, specs...)), Options{}), 100, 20)
	cursorTo(t, m, idAD7, "")
	send(m, "tab")
	for i, l := range strings.Split(m.screen(), "\n") {
		if w := ansi.StringWidth(l); w > 100 {
			t.Errorf("line %d width %d > 100", i, w)
		}
	}
	panel := strings.Fields(panelText(m))
	seen := map[string]bool{}
	for _, w := range panel {
		seen[w] = true
	}
	for _, w := range words {
		if !seen[w] {
			t.Errorf("word %q missing or broken in the panel", w)
		}
	}
}

func TestPanelScrollsAndClamps(t *testing.T) {
	var desc []string
	for i := 0; i < 60; i++ {
		desc = append(desc, "line")
	}
	specs := standardSpecs()
	specs[2].desc = strings.Join(desc, "\n")
	m := sized(New(source(board(t, specs...)), Options{}), 80, 10)
	cursorTo(t, m, idAD7, "")

	send(m, "ctrl+d")
	if m.detailTop != 0 {
		t.Errorf("ctrl+d with the panel closed: detailTop %d", m.detailTop)
	}
	send(m, "tab", "ctrl+d")
	if m.detailTop != 4 {
		t.Errorf("ctrl+d: detailTop %d, want 4", m.detailTop)
	}
	// The row (wrapped to the 32-column panel), a blank line and 60
	// description lines; 9 of them on screen.
	last := len(m.detailText(32)) - 9
	if last < 62-9 {
		t.Fatalf("panel has %d lines, want at least 62", last+9)
	}
	for i := 0; i < 30; i++ {
		send(m, "ctrl+d")
	}
	if m.detailTop != last {
		t.Errorf("ctrl+d to the end: detailTop %d, want %d", m.detailTop, last)
	}
	for i := 0; i < 30; i++ {
		send(m, "ctrl+u")
	}
	if m.detailTop != 0 {
		t.Errorf("ctrl+u to the top: detailTop %d, want 0", m.detailTop)
	}
	send(m, "ctrl+d", "down")
	if m.detailTop != 0 {
		t.Errorf("another task: detailTop %d, want 0", m.detailTop)
	}
}

func TestPanelHeaderShowsAliasAndShortID(t *testing.T) {
	m := sized(New(source(board(t, standardSpecs()...)), Options{}), 100, 20)
	cursorTo(t, m, idAD7, "")
	send(m, "tab")

	first, _, _ := strings.Cut(panelText(m), "\n")
	if want := "ad7/" + idAD7[:7] + ": "; !strings.HasPrefix(first, want) {
		t.Fatalf("panel header = %q, want prefix %q", first, want)
	}
}

func TestPanelHeaderTokenIsNotSplitInANarrowWindow(t *testing.T) {
	// Below minSplitWidth the panel takes the whole window; at 60 it is a
	// 24-column split. 12 is the narrowest width that fits "ad7/xxxxxxx:".
	for _, w := range []int{12, 20, 59, 60} {
		m := sized(New(source(board(t, standardSpecs()...)), Options{}), w, 20)
		cursorTo(t, m, idAD7, "")
		send(m, "tab")

		first := plainScreen(m)[0] // a full-width panel has no separator
		if w >= minSplitWidth {
			first, _, _ = strings.Cut(panelText(m), "\n")
		}
		if want := "ad7/" + idAD7[:7] + ":"; !strings.HasPrefix(first, want) {
			t.Errorf("width %d: panel header = %q, want prefix %q", w, first, want)
		}
	}
	// Narrower than the token, the wrap hard-breaks it at the panel width:
	// the first line is still "ad7/" and the start of the id together. A wrap
	// that took "/" as a breakpoint would leave "ad7/" alone on it.
	token := "ad7/" + idAD7[:7] + ":"
	for _, w := range []int{6, 8, 11} {
		m := sized(New(source(board(t, standardSpecs()...)), Options{}), w, 20)
		cursorTo(t, m, idAD7, "")
		send(m, "tab")

		if first, want := plainScreen(m)[0], token[:w]; first != want {
			t.Errorf("width %d: panel header = %q, want %q", w, first, want)
		}
	}
}
