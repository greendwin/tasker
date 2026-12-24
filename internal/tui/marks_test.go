package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func targetIDs(m *Model) []string {
	var ids []string
	for _, t := range m.targets() {
		ids = append(ids, t.ID)
	}
	return ids
}

func sameIDs(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }

func TestSpaceMarksAndMovesDown(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	send(m, "space")
	if !m.marked[idAB1] {
		t.Fatal("ab1 not marked")
	}
	if m.cursorLine().TaskID != idAD7 {
		t.Errorf("cursor on %q, want ad7", m.cursorLine().TaskID)
	}
	if !strings.HasPrefix(plainScreen(m)[1], "* ") {
		t.Errorf("marked line = %q", plainScreen(m)[1])
	}
	send(m, "up", "space")
	if m.marked[idAB1] {
		t.Error("second space did not unmark ab1")
	}
	send(m, "home", "space")
	if len(m.marked) != 0 {
		t.Errorf("space on a header marked %v", m.marked)
	}
	if m.cursor != 1 {
		t.Errorf("space on a header: cursor %d, want 1", m.cursor)
	}
}

func TestRowsHaveATwoColumnGutter(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	send(m, "space")
	send(m, "end") // cursor off the marked row
	for i, l := range plainScreen(m)[:len(m.displayRows())] {
		if i == m.displayRow(m.cursor) || l == "" {
			continue // the cursor row, or a blank row between groups
		}
		if !strings.HasPrefix(l, "  ") && !strings.HasPrefix(l, "* ") {
			t.Errorf("line %d = %q has no gutter", i, l)
		}
	}
}

func TestEscClearsMarks(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	send(m, "space", "space", "esc")
	if len(m.marked) != 0 {
		t.Errorf("marks after esc: %v", m.marked)
	}
}

func TestTargetsAreMarksInTreeOrderElseTheCursor(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	cursorTo(t, m, idZZ1, "")
	send(m, "space")
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	if got := targetIDs(m); !sameIDs(got, []string{idAD7, idZZ1}) {
		t.Errorf("targets = %v", got)
	}
	send(m, "esc")
	cursorTo(t, m, idCJ5, "")
	if got := targetIDs(m); !sameIDs(got, []string{idCJ5}) {
		t.Errorf("targets = %v", got)
	}
	cursorTo(t, m, "", "legacy:tooling")
	if got := m.targets(); got != nil {
		t.Errorf("targets on a header = %v", got)
	}
}

func TestMarksOutsideTheTreeAreDropped(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, "", "legacy:backend")
	send(m, "left")
	if got := targetIDs(m); !sameIDs(got, []string{idCJ5}) {
		t.Errorf("targets = %v", got)
	}
	send(m, "right")
	if m.marked[idAD7] {
		t.Error("unfolding brought ad7 back")
	}

	// ac3 is done, so it shows only with A on; A hides it again.
	send(m, "A")
	cursorTo(t, m, idAC3, "")
	send(m, "space", "A")
	if m.marked[idAC3] {
		t.Error("ac3 still marked after A hid it")
	}

	// A reload that deletes cj5 (a closed one would keep its row).
	specs := slices.Delete(standardSpecs(), 5, 6)
	m2 := sized(New(source(standardBoard(t), board(t, specs...)), Options{}), 80, 12)
	cursorTo(t, m2, idCJ5, "")
	send(m2, "space")
	m2.reload()
	if m2.marked[idCJ5] {
		t.Error("cj5 still marked after it was deleted")
	}
}

func TestHintsShowTheMarkCount(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 100, 12)
	send(m, "space", "space")
	if got := statusLine(m); !strings.HasPrefix(got, "[2 MARKED]  esc clear  s start  r review") {
		t.Errorf("status bar = %q", got)
	}
}

func TestMessageClearsOnTheNextKey(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 100, 12)
	m.setStatus("boom", true)
	if !strings.Contains(statusLine(m), "boom") {
		t.Fatal("message not shown")
	}
	send(m, "down")
	if strings.Contains(statusLine(m), "boom") {
		t.Errorf("message still shown: %q", statusLine(m))
	}
}

func TestMessageComesBeforeAReloadError(t *testing.T) {
	src := source(standardBoard(t))
	src.err = errors.New("disk on fire")
	m := sized(New(src, Options{}), 120, 12)
	m.reload()
	m.setStatus("note", false)
	if s := strings.TrimRight(statusLine(m), " "); !strings.HasSuffix(s, "note") {
		t.Errorf("status bar = %q, want the message", s)
	}
	send(m, "down")
	if s := strings.TrimRight(statusLine(m), " "); !strings.HasSuffix(s, "reload failed: disk on fire") {
		t.Errorf("status bar = %q, want the reload error", s)
	}
}

// Options.Warning is on the status bar from the start, until the next key.
func TestOptionsWarningShowsUntilTheNextKey(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{Warning: "careful"}), 100, 12)
	if !strings.Contains(statusLine(m), "careful") {
		t.Errorf("status bar = %q, want the warning", statusLine(m))
	}
	send(m, "down")
	if strings.Contains(statusLine(m), "careful") {
		t.Errorf("status bar = %q, want the warning gone", statusLine(m))
	}
}

// A long Options.Warning, such as the git-bug unimported-tickets hint, in a
// narrow window: the key hints are cut first, then the hint itself, and the
// status bar stays one line no wider than the window.
func TestLongWarningInANarrowStatusBarIsCutToOneLine(t *testing.T) {
	const hint = "tasker: 12 git-bug tickets are not on the board; tasker upgrade imports them."
	const width = 40
	m := sized(New(source(standardBoard(t)), Options{Warning: hint}), width, 12)
	screen := plainScreen(m)
	if len(screen) != 12 {
		t.Fatalf("screen has %d lines, want 12 (the status bar wrapped)", len(screen))
	}
	got := screen[len(screen)-1]
	if w := ansi.StringWidth(got); w > width {
		t.Errorf("status bar is %d cells wide, want at most %d: %q", w, width, got)
	}
	want := ansi.Truncate(hint, width, "…")
	if strings.TrimRight(got, " ") != want {
		t.Errorf("status bar = %q, want the hint cut to %q", got, want)
	}
	if strings.Contains(got, "space mark") {
		t.Errorf("status bar = %q, want the key hints cut first", got)
	}
}
