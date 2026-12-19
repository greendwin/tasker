package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/task"
)

// placeholder is the plain screen row holding the "── here:" label, or "".
func placeholder(m *Model) string {
	for _, l := range plainScreen(m) {
		if strings.Contains(l, "── here:") {
			return strings.TrimRight(l, " ")
		}
	}
	return ""
}

// moverAt starts move mode with zz1 marked and the cursor on af9, so the
// placeholder starts in the gap below af9.
func moverAt(t *testing.T, src *fakeSource) *Model {
	t.Helper()
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idZZ1, "")
	send(m, "space")
	cursorTo(t, m, idAF9, "")
	send(m, "m")
	if m.mode != modeMove {
		t.Fatalf("mode %v, want modeMove", m.mode)
	}
	return m
}

func TestMoveModeEnterAndEsc(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idAF9, "")
	send(m, "m")
	if m.mode != modeMove {
		t.Fatalf("mode %v", m.mode)
	}
	if !strings.HasPrefix(statusLine(m), "[MOVE]") {
		t.Errorf("status %q", statusLine(m))
	}
	if row := rowOf(t, m, "af9"); !strings.Contains(row, "moving") {
		t.Errorf("mover row %q", row)
	}
	if placeholder(m) == "" {
		t.Error("no placeholder drawn")
	}
	send(m, "esc")
	if m.mode != modeNormal || m.move != nil || placeholder(m) != "" {
		t.Errorf("after esc: mode %v", m.mode)
	}
	wantCalls(t, src)
}

func TestMoveModeKeepsMarksOnEsc(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 16)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "m", "esc")
	if !m.marked[idAD7] || !m.marked[idZZ1] {
		t.Errorf("marks %v", m.marked)
	}
}

func TestMoveModeIgnoresOtherKeys(t *testing.T) {
	src := source(standardBoard(t))
	m := moverAt(t, src)
	send(m, "d", "space", "c", "e", "#", "a", "A", "tab")
	wantCalls(t, src)
	if m.mode != modeMove || m.prompt != nil || m.edit != nil || m.detail {
		t.Errorf("mode %v prompt %v", m.mode, m.prompt)
	}
	if cmd := send(m, "q"); cmd == nil {
		t.Fatal("q: no command")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("q does not quit")
	}
}

func TestMoveModeOnHeaderWithoutMarks(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 16)
	cursorTo(t, m, "", "legacy:backend")
	send(m, "m")
	if m.mode != modeNormal {
		t.Errorf("mode %v", m.mode)
	}
}

func TestMoveModeRefusesStub(t *testing.T) {
	m := sized(New(source(stubBoard(t, task.Unreadable{ID: idNewer, Newer: true})), Options{}), 80, 16)
	cursorTo(t, m, idNewer, "")
	send(m, "m")
	if m.mode != modeNormal || !m.msgWarn || !strings.Contains(m.msg, "newer") {
		t.Errorf("mode %v msg %q", m.mode, m.msg)
	}
}

func TestSpotsForATaskRow(t *testing.T) {
	m := moverAt(t, source(standardBoard(t)))
	gap := m.lineOf(idAF9) + 1
	want := []spot{{kind: spotAttach, anchor: idAF9}, {kind: spotAfter, anchor: idAF9}, {kind: spotAfter, anchor: idAE2}, {kind: spotAfter, anchor: idAB1}}
	if got := m.spots(gap); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("spots = %v, want %v", got, want)
	}
	if m.move.gap != gap || m.move.level != 0 {
		t.Errorf("start gap %d level %d, want %d 0", m.move.gap, m.move.level, gap)
	}
}

func TestSpotsSkipMoverSubtree(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 16)
	cursorTo(t, m, idAE2, "")
	send(m, "m")
	gap := m.lineOf(idAF9) + 1
	want := []spot{{kind: spotAfter, anchor: idAB1}}
	if got := m.spots(gap); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("spots = %v, want %v", got, want)
	}
	if got := m.spots(m.lineOf(idAE2) + 1); len(got) != 0 {
		t.Errorf("gap inside the mover: %v", got)
	}
}

func TestSpotAfterHeader(t *testing.T) {
	m := moverAt(t, source(standardBoard(t)))
	gap := m.find(lineKey{"", "legacy:tooling"}) + 1
	got := m.spots(gap)
	if len(got) != 1 || got[0] != (spot{kind: spotFirstStory, cat: "legacy:tooling"}) {
		t.Fatalf("spots = %v", got)
	}
	if l := m.spotLabel(got[0]); l != "── here: first story in tooling" {
		t.Errorf("label %q", l)
	}
}

func TestSpotWithoutHeaders(t *testing.T) {
	b := board(t,
		taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a"},
		taskSpec{id: idCJ5, alias: "cj5", title: "Two", ord: "b"},
	)
	m := sized(New(source(b), Options{}), 80, 10)
	cursorTo(t, m, idCJ5, "")
	send(m, "m")
	got := m.spots(0)
	if len(got) != 1 || got[0] != (spot{kind: spotFirstStory}) {
		t.Fatalf("spots(0) = %v", got)
	}
	if l := m.spotLabel(got[0]); l != "── here: first story, no category" {
		t.Errorf("label %q", l)
	}
	send(m, "g")
	if m.move.gap != 0 || !strings.HasPrefix(placeholder(m), "  ── here: first story, no category") {
		t.Errorf("gap %d, placeholder %q", m.move.gap, placeholder(m))
	}
}

func TestUnreadableGroupGivesNoSpots(t *testing.T) {
	m := sized(New(source(stubBoard(t, task.Unreadable{ID: idNewer, Newer: true})), Options{}), 80, 16)
	cursorTo(t, m, idZZ1, "")
	send(m, "m")
	if m.mode != modeMove {
		t.Fatal("no move mode")
	}
	n := 0
	for g := 1; g <= len(m.lines); g++ {
		if m.lines[g-1].Cat == task.UnreadableGroup {
			n++
			if s := m.spots(g); len(s) != 0 {
				t.Errorf("gap %d below %q: %v", g, m.plain[g-1].Text, s)
			}
		}
	}
	if n == 0 {
		t.Fatal("no unreadable rows; the test proves nothing")
	}
	send(m, "G")
	if m.lines[m.move.gap-1].Cat == task.UnreadableGroup {
		t.Errorf("G landed below an unreadable row")
	}
}

func TestPlaceholderNavigation(t *testing.T) {
	m := moverAt(t, source(standardBoard(t)))
	if p := placeholder(m); p != `          ── here: first subtask of af9 "Revoke on logout"` {
		t.Errorf("attach: %q", p)
	}
	send(m, "h")
	if p := placeholder(m); p != `        ── here: after af9 "Revoke on logout"` {
		t.Errorf("h: %q", p)
	}
	send(m, "h", "left")
	if p := placeholder(m); p != `    ── here: after ab1 "Build authentication"` {
		t.Errorf("h h h: %q", p)
	}
	send(m, "h")
	if m.move.level != 3 {
		t.Errorf("h past the top: level %d", m.move.level)
	}
	send(m, "l")
	if p := placeholder(m); p != `      ── here: after ae2 "Refresh tokens"` {
		t.Errorf("l: %q", p)
	}
	send(m, "right", "l")
	if m.move.level != 0 {
		t.Errorf("l past attach: level %d", m.move.level)
	}
	send(m, "h", "j")
	if p := placeholder(m); p != "    ── here: first story in tooling" || m.move.level != 0 {
		t.Errorf("j: %q level %d", p, m.move.level)
	}
	send(m, "k")
	if m.move.gap != m.lineOf(idAF9)+1 {
		t.Errorf("k: gap %d", m.move.gap)
	}
	// The placeholder row sits right below af9, above the blank row.
	scr := plainScreen(m)
	for i, l := range scr {
		if strings.Contains(l, "af9:") {
			if !strings.Contains(scr[i+1], "── here:") || scr[i+2] != "" {
				t.Errorf("rows below af9: %q %q", scr[i+1], scr[i+2])
			}
		}
	}
	if m.cursorLine().TaskID != idAF9 {
		t.Error("the cursor moved")
	}
}

func TestPlaceholderScrollsIntoView(t *testing.T) {
	var specs []taskSpec
	for i := 0; i < 40; i++ {
		specs = append(specs, taskSpec{
			id:    fmt.Sprintf("%07d", i) + strings.Repeat("0", 33),
			alias: task.AliasSeq(i),
			title: "story " + strings.Repeat("long title ", 10),
			ord:   string(rune('a'+i/26)) + string(rune('a'+i%26)),
		})
	}
	for _, color := range []bool{false, true} {
		m := sized(New(source(board(t, specs...)), Options{Color: color}), 40, 10)
		send(m, "m", "G")
		if placeholder(m) == "" {
			t.Errorf("color %v: placeholder off screen", color)
		}
		for i, l := range strings.Split(m.screen(), "\n") {
			if w := ansi.StringWidth(l); w > 40 {
				t.Errorf("color %v: line %d width %d", color, i, w)
			}
		}
		send(m, "g")
		if placeholder(m) == "" {
			t.Errorf("color %v: g: placeholder off screen", color)
		}
		send(m, "pgdown")
		if placeholder(m) == "" || m.move.gap < 5 {
			t.Errorf("color %v: pgdown: gap %d", color, m.move.gap)
		}
	}
}

func TestCapitalMIsTheRefPrompt(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 16)
	cursorTo(t, m, idAF9, "")
	send(m, "M")
	if m.mode != modePrompt || m.prompt.label != "move under (empty for root): " {
		t.Errorf("mode %v prompt %+v", m.mode, m.prompt)
	}
}
