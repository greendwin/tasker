package tui

import (
	"errors"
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

// moverAt starts move mode with zz1 marked and the cursor on af9, and puts
// the placeholder in the gap below af9, at its deepest spot.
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
	aim(t, m, spot{kind: spotAttach, anchor: idAF9})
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
}

func TestSpotsSkipMoverSubtree(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 80, 16)
	cursorTo(t, m, idAE2, "")
	send(m, "m")
	if got := m.spots(m.lineOf(idAF9) + 1); len(got) != 0 {
		t.Errorf("gap below the mover's last row: %v", got)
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

// aim puts the placeholder on s, failing when no gap offers it.
func aim(t *testing.T, m *Model, s spot) {
	t.Helper()
	for g := 0; g <= len(m.lines); g++ {
		for i, x := range m.spots(g) {
			if x == s {
				m.move.gap, m.move.level = g, i
				m.noteKeeps() // as the keys that move it do
				return
			}
		}
	}
	t.Fatalf("no gap offers %v", s)
}

// moving starts move mode on the marked ids, or the cursor id when one is
// given alone.
func startMoving(t *testing.T, src *fakeSource, ids ...string) *Model {
	t.Helper()
	m := sized(New(src, Options{}), 80, 16)
	for _, id := range ids {
		cursorTo(t, m, id, "")
		if len(ids) > 1 {
			send(m, "space")
		}
	}
	send(m, "m")
	if m.mode != modeMove {
		t.Fatalf("mode %v", m.mode)
	}
	return m
}

func TestMoveAttach(t *testing.T) {
	src := source(standardBoard(t), standardBoard(t))
	m := startMoving(t, src, idZZ1)
	aim(t, m, spot{kind: spotAttach, anchor: idAD7})
	send(m, "enter")
	wantCalls(t, src, "CheckMove "+idZZ1+" "+idAD7, "Move "+idZZ1+` "`+idAD7+`"`, "OrderFront ["+idZZ1+"]")
	if src.commands != 1 || m.mode != modeNormal || m.move != nil {
		t.Errorf("commands %d mode %v", src.commands, m.mode)
	}
	if m.cursorLine().TaskID != idZZ1 {
		t.Errorf("cursor on %q", m.cursorLine().TaskID)
	}
	if src.summary.Verb != "move" || len(src.summary.Named) != 1 || src.summary.Named[0].ID != idZZ1 {
		t.Errorf("summary %+v", src.summary)
	}
}

func TestMoveAfterSubtask(t *testing.T) {
	src := source(standardBoard(t), standardBoard(t))
	m := sized(New(src, Options{}), 80, 16)
	send(m, "A")
	cursorTo(t, m, idZZ1, "")
	send(m, "m")
	aim(t, m, spot{kind: spotAfter, anchor: idAC3})
	send(m, "enter")
	wantCalls(t, src, "CheckMove "+idZZ1+" "+idAB1, "Move "+idZZ1+` "`+idAB1+`"`, "Order "+idAC3+" ["+idZZ1+"]")
}

func TestMoveAfterStoryChangesCategory(t *testing.T) {
	src := source(standardBoard(t), standardBoard(t))
	m := startMoving(t, src, idAF9)
	aim(t, m, spot{kind: spotAfter, anchor: idCJ5})
	send(m, "enter")
	wantCalls(t, src, "CheckMove "+idAF9+" ", "MoveToCategory "+idAF9+` "legacy:tooling"`, "Order "+idCJ5+" ["+idAF9+"]")
	if src.summary.Target != "to tooling" {
		t.Errorf("target %q", src.summary.Target)
	}
}

func TestMoveFirstStoryUngroups(t *testing.T) {
	src := source(standardBoard(t), standardBoard(t))
	m := startMoving(t, src, idCJ5)
	aim(t, m, spot{kind: spotFirstStory, cat: ""})
	send(m, "enter")
	wantCalls(t, src, "CheckMove "+idCJ5+" ", "MoveToCategory "+idCJ5+` ""`, "OrderFront ["+idCJ5+"]")
	if src.summary.Target != "to no category" {
		t.Errorf("target %q", src.summary.Target)
	}
}

func TestMoveSeveralTopMostInTreeOrder(t *testing.T) {
	src := source(standardBoard(t), standardBoard(t))
	m := startMoving(t, src, idZZ1, idAF9, idAE2)
	if fmt.Sprint(m.move.movers) != fmt.Sprint([]string{idAE2, idZZ1}) {
		t.Fatalf("movers %v", m.move.movers)
	}
	aim(t, m, spot{kind: spotAttach, anchor: idCJ5})
	send(m, "enter")
	wantCalls(t, src,
		"CheckMove "+idAE2+" "+idCJ5, "CheckMove "+idZZ1+" "+idCJ5,
		"Move "+idAE2+` "`+idCJ5+`"`, "Move "+idZZ1+` "`+idCJ5+`"`,
		"OrderFront ["+idAE2+" "+idZZ1+"]")
	if n := src.summary.Named; len(n) != 2 || n[0].ID != idAE2 || n[1].ID != idZZ1 {
		t.Errorf("named %v", n)
	}
	if len(m.marked) != 0 {
		t.Errorf("marks %v", m.marked)
	}
}

func TestMoveRefusalWritesNothingAndStays(t *testing.T) {
	src := source(standardBoard(t), standardBoard(t))
	src.checkMoveErr = map[string]error{idZZ1: errors.New("tasker: nope")}
	m := startMoving(t, src, idZZ1)
	aim(t, m, spot{kind: spotAttach, anchor: idAD7})
	gap := m.move.gap
	send(m, "enter")
	wantCalls(t, src, "CheckMove "+idZZ1+" "+idAD7)
	if m.mode != modeMove || m.move.gap != gap || !strings.Contains(m.msg, "nope") {
		t.Errorf("mode %v gap %d msg %q", m.mode, m.move.gap, m.msg)
	}
}

func TestMovePullBackIsReported(t *testing.T) {
	b := standardBoard(t)
	src := source(b, standardBoard(t))
	src.pulled = []*task.Task{b.Tasks[idAB1]}
	m := startMoving(t, src, idZZ1)
	aim(t, m, spot{kind: spotAttach, anchor: idAD7})
	send(m, "enter")
	if a := src.summary.Also; len(a) != 1 || a[0].Label != "pulled back" || a[0].Tasks[0].ID != idAB1 {
		t.Errorf("also %+v", a)
	}
}

func TestMoveNothingMoved(t *testing.T) {
	src := source(standardBoard(t), standardBoard(t))
	src.unchanged = true
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "m")
	aim(t, m, spot{kind: spotAfter, anchor: idCJ5})
	send(m, "enter")
	if len(src.calls) == 0 {
		t.Error("no calls logged")
	}
	if m.mode != modeNormal || m.msg != "nothing moved" || !m.marked[idZZ1] {
		t.Errorf("mode %v msg %q marks %v", m.mode, m.msg, m.marked)
	}
}

func TestMoveModeReloadKeepsSpot(t *testing.T) {
	more := append(standardSpecs(), taskSpec{id: "8new000000000000000000000000000000000new", alias: "nw1", title: "Fresh", ord: "0", cat: "backend"})
	src := watched(standardBoard(t), board(t, more...))
	m := startMoving(t, src, idZZ1)
	want := spot{kind: spotAfter, anchor: idAB1}
	aim(t, m, want)
	gap := m.move.gap
	m.Update(changedMsg{})
	if m.mode != modeMove {
		t.Fatalf("mode %v after reload", m.mode)
	}
	if s, _ := m.currentSpot(); s != want || m.move.gap != gap+1 {
		t.Errorf("spot %v gap %d, want %v gap %d", s, m.move.gap, want, gap+1)
	}
}

func TestMoveModeReloadDropsVanishedMover(t *testing.T) {
	src := watched(standardBoard(t), deletedElsewhere(t, idCJ5))
	m := startMoving(t, src, idZZ1, idCJ5)
	m.Update(changedMsg{})
	if m.mode != modeMove || fmt.Sprint(m.move.movers) != fmt.Sprint([]string{idZZ1}) {
		t.Errorf("mode %v movers %v", m.mode, m.move)
	}
}

func TestMoveModeReloadEndsWhenNoMovers(t *testing.T) {
	src := watched(standardBoard(t), deletedElsewhere(t, idZZ1))
	m := startMoving(t, src, idZZ1)
	m.Update(changedMsg{})
	if m.mode != modeNormal || m.move != nil {
		t.Errorf("mode %v", m.mode)
	}
	if placeholder(m) != "" {
		t.Error("placeholder still drawn")
	}
}

func TestMoveModeReloadWithAnchorGone(t *testing.T) {
	src := watched(standardBoard(t), deletedElsewhere(t, idAF9))
	m := startMoving(t, src, idZZ1)
	aim(t, m, spot{kind: spotAttach, anchor: idAF9})
	m.Update(changedMsg{})
	if m.mode != modeMove || len(m.spots(m.move.gap)) == 0 {
		t.Errorf("mode %v gap %d", m.mode, m.move.gap)
	}
}

func TestMovedRevealedClosedTaskKeepsItsRow(t *testing.T) {
	src := source(standardBoard(t))
	src.boards = append(src.boards, func() *task.Board {
		specs := standardSpecs()
		for i := range specs {
			if specs[i].id == idAC3 {
				specs[i].parent, specs[i].ord = idCJ5, "a"
			}
		}
		return board(t, specs...)
	}())
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idAB1, "")
	send(m, "a")
	cursorTo(t, m, idAC3, "")
	send(m, "m")
	aim(t, m, spot{kind: spotAttach, anchor: idCJ5})
	send(m, "enter")
	if m.cursorLine().TaskID != idAC3 {
		t.Errorf("cursor on %q, want ac3", m.cursorLine().TaskID)
	}
}

func TestMoveModeReloadReappliesTopMost(t *testing.T) {
	specs := standardSpecs()
	for i := range specs {
		if specs[i].id == idZZ1 {
			specs[i].parent, specs[i].ord = idCJ5, "a"
		}
	}
	src := watched(standardBoard(t), board(t, specs...))
	m := startMoving(t, src, idZZ1, idCJ5)
	m.Update(changedMsg{})
	if m.mode != modeMove || fmt.Sprint(m.move.movers) != fmt.Sprint([]string{idCJ5}) {
		t.Errorf("movers %v", m.move)
	}
}

func TestMoveModeEndsWithANoticeWhenMoversVanish(t *testing.T) {
	src := watched(standardBoard(t), deletedElsewhere(t, idZZ1))
	m := startMoving(t, src, idZZ1)
	m.Update(changedMsg{})
	if m.msg != "nothing moved: the tasks left the view" || !m.msgWarn {
		t.Errorf("msg %q", m.msg)
	}
}

// i8, TUI side only: the fake source reports unchanged, so this pins how move
// mode reports it (nothing moved, marks kept); the app tests pin when a real
// move is a no-op.
func TestMoveModeRootToWhereItIsSaysNothingMoved(t *testing.T) {
	src := source(standardBoard(t), standardBoard(t))
	src.unchanged = true
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idAF9, "")
	send(m, "space", "m")
	aim(t, m, spot{kind: spotFirstStory, cat: "legacy:tooling"})
	send(m, "enter")
	if m.mode != modeNormal || m.msg != "nothing moved" || !m.marked[idAF9] {
		t.Errorf("mode %v msg %q marks %v", m.mode, m.msg, m.marked)
	}
}

func TestMoveStartsBeforeTheSelection(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	m := startMoving(t, src, idAE2)
	if m.move.gap != m.lineOf(idAE2) {
		t.Errorf("start gap %d, want %d (the line of ae2)", m.move.gap, m.lineOf(idAE2))
	}
	if p := placeholder(m); p != `      ── here: after ad7 "Implement JWT tokens"` {
		t.Errorf("placeholder %q", p)
	}
	send(m, "enter")
	wantCalls(t, src)
	if src.commands != 0 || m.mode != modeNormal || m.msg != "nothing moved" {
		t.Errorf("commands %d mode %v msg %q", src.commands, m.mode, m.msg)
	}
}

// Board siblings include hidden closed tasks: ad7 follows the hidden ac3, so
// first subtask of ab1 would move it, and the gap before ad7 has no spot
// that keeps it where it is.
func TestMoveBehindAHiddenClosedSibling(t *testing.T) {
	t.Parallel()
	m := startMoving(t, source(standardBoard(t)), idAD7)
	if m.spotKeeps(spot{kind: spotAttach, anchor: idAB1}) {
		t.Error("first subtask of ab1 keeps ad7 where it is, over the hidden ac3")
	}
	if !m.spotKeeps(spot{kind: spotAfter, anchor: idAC3}) {
		t.Error("after ac3 moves ad7")
	}
	if !m.gapUseful(m.lineOf(idAD7)) {
		t.Error("the gap before ad7 is not useful")
	}
	if s, _ := m.currentSpot(); m.move.gap != m.lineOf(idAD7) || s != (spot{kind: spotAttach, anchor: idAB1}) {
		t.Errorf("start gap %d at %v, want %d (right above ad7) at first subtask of ab1", m.move.gap, s, m.lineOf(idAD7))
	}
}

// A last row behind a hidden sibling starts in its own parent, not in the next
// story or category below it, nor inside the row above it.
func TestMoveStartsInTheParentBehindAHiddenSibling(t *testing.T) {
	t.Parallel()
	specs := []taskSpec{
		{id: idAB1, alias: "ab1", title: "Story", ord: "a", cat: "backend"},
		{id: idAE2, alias: "ae2", title: "Shown", parent: idAB1, ord: "a"},
		{id: idAF9, alias: "af9", title: "Deeper", parent: idAE2, ord: "a"},
		{id: idAC3, alias: "ac3", title: "Hidden", parent: idAB1, ord: "b", status: task.StatusDone},
		{id: idAD7, alias: "ad7", title: "Moved", parent: idAB1, ord: "c"},
		{id: idCJ5, alias: "cj5", title: "Next story", ord: "b", cat: "tooling"},
	}
	m := startMoving(t, source(board(t, specs...)), idAD7)
	if s, _ := m.currentSpot(); m.move.gap != m.lineOf(idAD7) || s != (spot{kind: spotAfter, anchor: idAE2}) {
		t.Errorf("start gap %d at %v, want %d at after ae2", m.move.gap, s, m.lineOf(idAD7))
	}
}

func TestMoveStepsSkipNoOpGaps(t *testing.T) {
	t.Parallel()
	// cj5 is tooling's only story: the gap below the tooling header only
	// offers where it is. The mode opens there all the same.
	m := startMoving(t, source(standardBoard(t)), idCJ5)
	start := m.lineOf(idCJ5)
	if m.move.gap != start || m.gapUseful(start) {
		t.Fatalf("start gap %d (useful %v), want %d", m.move.gap, m.gapUseful(start), start)
	}
	if p := placeholder(m); p != "    ── here: first story in tooling" {
		t.Errorf("placeholder %q", p)
	}
	send(m, "j")
	if want := m.find(lineKey{"", ""}) + 1; m.move.gap != want {
		t.Errorf("j: gap %d, want %d (below the uncategorized header)", m.move.gap, want)
	}
	send(m, "k")
	if want := m.lineOf(idAF9) + 1; m.move.gap != want {
		t.Errorf("k: gap %d, want %d (past the no-op start gap)", m.move.gap, want)
	}
	send(m, "j")
	if want := m.find(lineKey{"", ""}) + 1; m.move.gap != want {
		t.Errorf("j again: gap %d, want %d", m.move.gap, want)
	}

	// A start gap with a real spot stays reachable.
	m = startMoving(t, source(standardBoard(t)), idAE2)
	start = m.move.gap
	send(m, "j")
	if want := m.find(lineKey{"", "legacy:tooling"}) + 1; m.move.gap != want {
		t.Errorf("ae2: j: gap %d, want %d (past ae2's own rows)", m.move.gap, want)
	}
	send(m, "k")
	if m.move.gap != start {
		t.Errorf("ae2: k: gap %d, want the start gap %d", m.move.gap, start)
	}
}

func TestMoveWithMarksStartsBeforeTheFirst(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 16)
	send(m, "A")
	for _, id := range []string{idAD7, idAE2} {
		cursorTo(t, m, id, "")
		send(m, "space")
	}
	send(m, "m")
	if m.mode != modeMove {
		t.Fatalf("mode %v", m.mode)
	}
	if m.move.gap != m.lineOf(idAD7) {
		t.Errorf("start gap %d, want %d (the line of ad7)", m.move.gap, m.lineOf(idAD7))
	}
	if s, _ := m.currentSpot(); s != (spot{kind: spotAfter, anchor: idAC3}) {
		t.Errorf("start spot %v, want after ac3", s)
	}
	send(m, "enter")
	wantCalls(t, src)
	if m.msg != "nothing moved" || !m.marked[idAD7] || !m.marked[idAE2] {
		t.Errorf("msg %q marks %v", m.msg, m.marked)
	}
}

// Marked rows that are not adjacent siblings have no spot that keeps them
// all where they are: every gap with spots is useful.
func TestMoveWithSpreadMarksHasNoNoOpGap(t *testing.T) {
	t.Parallel()
	m := startMoving(t, source(standardBoard(t)), idAD7, idZZ1)
	for g := 0; g <= len(m.lines); g++ {
		if len(m.spots(g)) > 0 && !m.gapUseful(g) {
			t.Errorf("gap %d is not useful", g)
		}
	}
}

func TestMoveOnASingleStoryBoard(t *testing.T) {
	t.Parallel()
	src := source(board(t, taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a"}))
	m := sized(New(src, Options{}), 80, 10)
	send(m, "m")
	if m.mode != modeMove {
		t.Fatalf("mode %v", m.mode)
	}
	gap := m.move.gap
	for _, k := range []string{"j", "k", "G", "g", "pgdown", "pgup"} {
		send(m, k)
		if m.move.gap != gap {
			t.Errorf("%s: gap %d, want %d", k, m.move.gap, gap)
		}
	}
	send(m, "enter")
	wantCalls(t, src)
	if m.mode != modeNormal || m.msg != "nothing moved" {
		t.Errorf("mode %v msg %q", m.mode, m.msg)
	}
}

// A reload keeps move mode open on a board where every gap is a no-op.
func TestMoveOnASingleStoryBoardSurvivesAReload(t *testing.T) {
	t.Parallel()
	one := taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a"}
	src := watched(board(t, one), board(t, one))
	m := sized(New(src, Options{}), 80, 10)
	send(m, "m")
	gap := m.move.gap
	m.Update(changedMsg{})
	if m.mode != modeMove || m.move.gap != gap {
		t.Errorf("mode %v move %+v, want move mode at gap %d", m.mode, m.move, gap)
	}
}

// loneChildOfStub holds only stub N1 and its readable child: no gap offers
// the child a spot.
func loneChildOfStub(t *testing.T) *task.Board {
	t.Helper()
	b := task.NewBoardWith([]task.Snapshot{{ID: idChildOfStub, Title: "child",
		Labels: []string{task.AliasPrefix + "c1", task.OrdPrefix + "m", task.ParentPrefix + idNewer}}},
		[]task.Unreadable{{ID: idNewer, Newer: true}})
	if len(b.Repairs) != 0 {
		t.Fatalf("fixture board needed repairs: %v", b.Repairs)
	}
	return b
}

// A reload that leaves the movers nowhere to go ends move mode and says why.
func TestMoveModeReloadWithNowhereLeftSaysSo(t *testing.T) {
	t.Parallel()
	src := watched(underStubBoard(t), loneChildOfStub(t))
	m := sized(New(src, Options{}), 80, 30)
	cursorTo(t, m, idChildOfStub, "")
	send(m, "m")
	if m.mode != modeMove {
		t.Fatalf("mode %v", m.mode)
	}
	m.Update(changedMsg{})
	if m.mode != modeNormal || m.move != nil {
		t.Fatalf("mode %v move %+v, want move mode ended", m.mode, m.move)
	}
	if m.msg != nowhereLeft || !m.msgWarn {
		t.Errorf("msg %q warn %t, want %q", m.msg, m.msgWarn, nowhereLeft)
	}
}

// A reload that changes nothing keeps the placeholder in the gap move mode
// opened at, though nothing moves from there: enter still moves nothing.
func TestMoveModeReloadKeepsTheStartGap(t *testing.T) {
	t.Parallel()
	src := watched(standardBoard(t), standardBoard(t))
	m := startMoving(t, src, idCJ5)
	start := m.move.gap
	if m.gapUseful(start) {
		t.Fatalf("start gap %d is useful", start)
	}
	m.Update(changedMsg{})
	if m.mode != modeMove || m.move.gap != start {
		t.Fatalf("mode %v gap %d, want move mode at the start gap %d", m.mode, m.move.gap, start)
	}
	send(m, "enter")
	wantCalls(t, src)
	if m.mode != modeNormal || m.msg != "nothing moved" {
		t.Errorf("mode %v msg %q", m.mode, m.msg)
	}
}

// A useful gap that a reload turns into a no-op gives the placeholder up to
// the nearest useful gap.
func TestMoveModeReloadLeavesAGapThatBecameANoOp(t *testing.T) {
	t.Parallel()
	specs := standardSpecs()
	for i := range specs {
		if specs[i].id == idZZ1 {
			// zz1 lands in tooling, first: below the tooling header is now
			// where it already is.
			specs[i].cat, specs[i].ord = "tooling", "a5"
		}
	}
	src := watched(standardBoard(t), board(t, specs...))
	m := startMoving(t, src, idZZ1)
	aim(t, m, spot{kind: spotFirstStory, cat: "legacy:tooling"})
	gap := m.move.gap
	if !m.gapUseful(gap) {
		t.Fatalf("gap %d below tooling is not useful", gap)
	}
	m.Update(changedMsg{})
	if i := m.find(lineKey{"", "legacy:tooling"}); i < 0 || m.gapUseful(i+1) {
		t.Fatalf("after the reload the gap below tooling (line %d) is still useful", i)
	}
	if m.mode != modeMove || !m.gapUseful(m.move.gap) {
		t.Errorf("mode %v gap %d (useful %t), want a useful gap", m.mode, m.move.gap, m.gapUseful(m.move.gap))
	}
}

// A block of moving rows is stepped over whole, its subtasks and the gap right
// below it too: the placeholder there would read the same as above the block.
func TestPlaceholderStepsOverTheMovingBlock(t *testing.T) {
	t.Parallel()
	m := startMoving(t, source(standardBoard(t)), idAD7, idAE2)
	for g := 1; g <= len(m.lines); g++ {
		if id := m.lines[g-1].TaskID; m.moving(id) && len(m.spots(g)) > 0 {
			t.Errorf("below the moving %s: spots %v", id[:7], m.spots(g))
		}
	}
	above, below := m.lineOf(idAD7), m.find(lineKey{"", "legacy:tooling"})+1
	m.move.gap, m.move.level = above, 0
	send(m, "j")
	if m.move.gap != below {
		t.Errorf("j: gap %d, want %d (below the tooling header)", m.move.gap, below)
	}
	send(m, "k")
	if m.move.gap != above {
		t.Errorf("k: gap %d, want %d (above the block)", m.move.gap, above)
	}
}

// Marks that are spread apart leave the gaps between them that are not right
// below one of them.
func TestPlaceholderStepsOverEverySpreadMark(t *testing.T) {
	t.Parallel()
	m := startMoving(t, source(standardBoard(t)), idAD7, idCJ5)
	for g := 1; g <= len(m.lines); g++ {
		moving := m.moving(m.lines[g-1].TaskID)
		if got := len(m.spots(g)) > 0; got == moving {
			t.Errorf("gap %d below %q: offered %t, moving %t", g, m.plain[g-1].Text, got, moving)
		}
	}
}

// ctrl with an arrow or the wheel takes the placeholder from category to
// category, to the first story of each.
func TestCtrlArrowMovesThePlaceholderByCategory(t *testing.T) {
	t.Parallel()
	for name, turn := range map[string]func(m *Model, dir string){
		"arrow": func(m *Model, dir string) { send(m, "ctrl+"+dir) },
		"wheel": func(m *Model, dir string) {
			wheelWith(m, tea.ModCtrl, 5, 5, map[string]tea.MouseButton{"up": tea.MouseWheelUp, "down": tea.MouseWheelDown}[dir])
		},
	} {
		m := startMoving(t, source(standardBoard(t)), idAE2)
		start := m.move.gap
		for i, c := range []struct{ dir, cat string }{
			{"down", "legacy:tooling"}, {"down", ""}, {"down", ""}, {"up", "legacy:tooling"}, {"up", "legacy:backend"}, {"up", "legacy:backend"},
		} {
			turn(m, c.dir)
			if s, _ := m.currentSpot(); s != (spot{kind: spotFirstStory, cat: c.cat}) {
				t.Errorf("%s: step %d %s: spot %+v, want first story in %q", name, i, c.dir, s, c.cat)
			}
		}
		if m.cursorLine().TaskID != idAE2 || m.move.gap == start {
			t.Errorf("%s: cursor on %+v, gap %d", name, m.cursorLine(), m.move.gap)
		}
	}
}

// Where the first story's place is where the moved story is, the jump goes on
// to the next category that moves it.
func TestCtrlArrowSkipsTheMoversOwnPlace(t *testing.T) {
	t.Parallel()
	m := startMoving(t, source(standardBoard(t)), idCJ5) // tooling's only story
	send(m, "ctrl+down", "ctrl+up")
	if s, _ := m.currentSpot(); s != (spot{kind: spotFirstStory, cat: "legacy:backend"}) {
		t.Errorf("spot %+v, want first story in backend", s)
	}
}
