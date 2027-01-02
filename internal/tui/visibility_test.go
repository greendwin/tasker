package tui

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

const (
	idCJ6 = "6cj6000000000000000000000000000000000cj6"
	idCK8 = "6ck8000000000000000000000000000000000ck8"
	idCK9 = "6ck9000000000000000000000000000000000ck9"
	idZZ3 = "7zz3000000000000000000000000000000000zz3"
)

// specsWith is standardSpecs with the statuses in st changed and extra added.
func specsWith(st map[string]task.Status, extra ...taskSpec) []taskSpec {
	specs := standardSpecs()
	for i := range specs {
		if s, ok := st[specs[i].id]; ok {
			specs[i].status = s
		}
	}
	return append(specs, extra...)
}

// drawn reports whether task id has a line, and its plain text.
func drawn(m *Model, id string) (string, bool) {
	for i, l := range m.lines {
		if l.TaskID == id {
			return m.plain[i].Text, true
		}
	}
	return "", false
}

func plainTree(m *Model) string {
	var out []string
	for _, l := range m.plain {
		out = append(out, l.Text)
	}
	return strings.Join(out, "\n")
}

func TestDoneTaskKeepsItsRow(t *testing.T) {
	done := board(t, specsWith(map[string]task.Status{idAF9: task.StatusDone})...)
	m := sized(New(source(standardBoard(t), done), Options{}), 100, 20)
	cursorTo(t, m, idAF9, "")
	send(m, "d")
	text, ok := drawn(m, idAF9)
	if !ok || !strings.Contains(text, "[x] Revoke on logout") {
		t.Fatalf("af9 not drawn as done:\n%s", plainTree(m))
	}
	if m.cursorLine().TaskID != idAF9 {
		t.Errorf("cursor left af9: %+v", m.cursorLine())
	}
}

func TestTaskClosedElsewhereKeepsItsRow(t *testing.T) {
	done := board(t, specsWith(map[string]task.Status{idAF9: task.StatusDone})...)
	m := sized(New(source(standardBoard(t), done), Options{}), 100, 20)
	m.Update(changedMsg{})
	if _, ok := drawn(m, idAF9); !ok {
		t.Fatalf("af9 vanished on reload:\n%s", plainTree(m))
	}
}

// keptAF9 is a model where af9 closed after it was drawn open.
func keptAF9(t *testing.T) *Model {
	t.Helper()
	done := board(t, specsWith(map[string]task.Status{idAF9: task.StatusDone})...)
	m := sized(New(source(standardBoard(t), done), Options{}), 100, 20)
	m.Update(changedMsg{})
	wantDrawn(t, m, "the reload", idAF9, true)
	return m
}

func wantDrawn(t *testing.T, m *Model, after, id string, want bool) {
	t.Helper()
	if _, ok := drawn(m, id); ok != want {
		t.Fatalf("after %s: %s drawn %t, want %t:\n%s", after, id, ok, want, plainTree(m))
	}
}

func TestKeptRowSurvivesFold(t *testing.T) {
	m := keptAF9(t)
	cursorTo(t, m, "", "legacy:backend")
	send(m, "h", "l")
	wantDrawn(t, m, "fold", idAF9, true)
}

func TestCapitalAOffHidesKeptRows(t *testing.T) {
	m := keptAF9(t)
	send(m, "A")
	wantDrawn(t, m, "A", idAF9, true)
	send(m, "A")
	wantDrawn(t, m, "A twice", idAF9, false)
	wantDrawn(t, m, "A twice", idAB1, true)
}

// Hiding ends what was kept so far; a task closed later is kept again.
func TestTaskClosedAfterHidingIsKept(t *testing.T) {
	done := board(t, specsWith(map[string]task.Status{idAF9: task.StatusDone})...)
	m := sized(New(source(standardBoard(t), done), Options{}), 100, 20)
	send(m, "A", "A")
	m.Update(changedMsg{})
	wantDrawn(t, m, "the reload", idAF9, true)
}

func TestAHidesKeptRowsOfItsStory(t *testing.T) {
	for _, on := range []struct{ name, id, cat string }{
		{"story", idAB1, ""}, {"header", "", "legacy:backend"},
	} {
		t.Run(on.name, func(t *testing.T) {
			m := keptAF9(t)
			cursorTo(t, m, on.id, on.cat)
			send(m, "a") // ac3 was still hidden
			wantDrawn(t, m, "a", idAF9, true)
			wantDrawn(t, m, "a", idAC3, true)
			send(m, "a")
			wantDrawn(t, m, "a twice", idAF9, false)
			wantDrawn(t, m, "a twice", idAC3, false)
		})
	}
}

func TestAHidesAtOnceWhenAllClosedAreDrawn(t *testing.T) {
	open := []taskSpec{
		{id: idAB1, alias: "ab1", title: "One", ord: "a", cat: "tooling"},
		{id: idAC3, alias: "ac3", title: "Sub one", parent: idAB1, ord: "a"},
		{id: idCJ5, alias: "cj5", title: "Two", ord: "b", cat: "tooling"},
		{id: idCJ6, alias: "cj6", title: "Sub two", parent: idCJ5, ord: "a"},
	}
	closed := append([]taskSpec(nil), open...)
	closed[1].status, closed[3].status = task.StatusDone, task.StatusDone
	for _, tc := range []struct {
		name, id, cat string
		other         bool // whether the other story's row stays
	}{
		{"story", idAB1, "", true}, {"header", "", "legacy:tooling", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := sized(New(source(board(t, open...), board(t, closed...)), Options{}), 100, 20)
			m.Update(changedMsg{})
			cursorTo(t, m, tc.id, tc.cat)
			send(m, "a")
			wantDrawn(t, m, "a", idAC3, false)
			wantDrawn(t, m, "a", idCJ6, tc.other)
			send(m, "a")
			wantDrawn(t, m, "a twice", idAC3, true)
		})
	}
}

// An explicit hide also ends what a filter keeps on screen.
func TestHidingUnderAFilter(t *testing.T) {
	m := keptAF9(t)
	send(m, "/", "r", "e", "v", "o", "k", "e", "enter")
	wantDrawn(t, m, "the filter", idAF9, true)
	send(m, "A", "A")
	wantDrawn(t, m, "A twice", idAF9, false)
}

func TestKeptRowUnderClosedStory(t *testing.T) {
	closed := board(t, specsWith(map[string]task.Status{
		idAB1: task.StatusDone, idAD7: task.StatusDone, idAE2: task.StatusDone, idAF9: task.StatusDone,
	})...)
	m := sized(New(source(standardBoard(t), closed), Options{}), 100, 20)
	m.Update(changedMsg{})
	ab1, ab := drawn(m, idAB1)
	ae2, ae := drawn(m, idAE2)
	af9, af := drawn(m, idAF9)
	if !ab || !ae || !af {
		t.Fatalf("kept chain not drawn:\n%s", plainTree(m))
	}
	if !strings.HasPrefix(ab1, "  ab1:") || !strings.HasPrefix(ae2, "    ae2:") || !strings.HasPrefix(af9, "      af9:") {
		t.Errorf("kept chain not nested:\n%s", plainTree(m))
	}
	if m.lineOf(idAB1) > m.lineOf(idAE2) || m.lineOf(idAE2) > m.lineOf(idAF9) {
		t.Errorf("kept chain out of order:\n%s", plainTree(m))
	}
}

func TestRevealedClosedIsNotKept(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 100, 20)
	cursorTo(t, m, idAB1, "")
	send(m, "a")
	if _, ok := drawn(m, idAC3); !ok {
		t.Fatalf("a did not reveal ac3:\n%s", plainTree(m))
	}
	send(m, "a")
	if _, ok := drawn(m, idAC3); ok {
		t.Errorf("ac3 still drawn after a hid it:\n%s", plainTree(m))
	}
}

func TestAOnTaskTogglesItsStory(t *testing.T) {
	b := board(t, specsWith(nil,
		taskSpec{id: idCJ6, alias: "cj6", title: "Old lint", parent: idCJ5, ord: "a", status: task.StatusDone})...)
	m := sized(New(source(b), Options{}), 100, 20)
	cursorTo(t, m, idAF9, "")
	send(m, "a")
	if _, ok := drawn(m, idAC3); !ok {
		t.Errorf("ac3 not revealed:\n%s", plainTree(m))
	}
	if _, ok := drawn(m, idCJ6); ok {
		t.Errorf("cj6 revealed from another story:\n%s", plainTree(m))
	}
	if strings.Contains(plainTree(m), "[ ]") {
		t.Errorf("pending markers without A:\n%s", plainTree(m))
	}
}

func TestAOnHeaderIsThreeState(t *testing.T) {
	b := board(t, specsWith(nil,
		taskSpec{id: idCJ6, alias: "cj6", title: "Old lint", parent: idCJ5, ord: "a", status: task.StatusDone},
		taskSpec{id: idCK8, alias: "ck8", title: "Formatter", ord: "d", cat: "tooling"},
		taskSpec{id: idCK9, alias: "ck9", title: "Old format", parent: idCK8, ord: "a", status: task.StatusDone})...)
	m := sized(New(source(b), Options{}), 100, 24)
	cursorTo(t, m, idAB1, "")
	send(m, "a")
	cursorTo(t, m, idCJ5, "")
	send(m, "a")
	shown := func() (bool, bool) {
		_, a := drawn(m, idCJ6)
		_, c := drawn(m, idCK9)
		return a, c
	}
	if a, c := shown(); !a || c {
		t.Fatalf("setup: cj6 %t ck9 %t", a, c)
	}
	cursorTo(t, m, "", "legacy:tooling")
	send(m, "a")
	if a, c := shown(); !a || !c {
		t.Errorf("mixed header did not show all: cj6 %t ck9 %t", a, c)
	}
	send(m, "a")
	if a, c := shown(); a || c {
		t.Errorf("all-shown header did not hide all: cj6 %t ck9 %t", a, c)
	}
	if _, ok := drawn(m, idAC3); !ok {
		t.Errorf("backend's choice changed by the tooling header:\n%s", plainTree(m))
	}
}

func TestAOnUncategorizedHeader(t *testing.T) {
	b := board(t, specsWith(nil,
		taskSpec{id: idZZ3, alias: "zz3", title: "Old end", parent: idZZ1, ord: "a", status: task.StatusDone})...)
	m := sized(New(source(b), Options{}), 100, 20)
	cursorTo(t, m, "", "")
	send(m, "a")
	if _, ok := drawn(m, idZZ3); !ok {
		t.Errorf("zz2 not revealed:\n%s", plainTree(m))
	}
	if _, ok := drawn(m, idAC3); ok {
		t.Errorf("ac3 revealed by the uncategorized header:\n%s", plainTree(m))
	}

	s := sized(New(source(stubBoard(t, task.Unreadable{ID: idNewer, Newer: true})), Options{}), 100, 20)
	before := plainTree(s)
	cursorTo(t, s, "", task.UnreadableGroup)
	send(s, "a")
	if after := plainTree(s); after != before {
		t.Errorf("a on the stub group changed the tree:\n%s\nwant:\n%s", after, before)
	}
}

func TestCapitalAIsGlobalAndClearsShown(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 100, 20)
	cursorTo(t, m, idAB1, "")
	send(m, "a", "A")
	if !strings.Contains(plainTree(m), "[ ]") {
		t.Errorf("A shows no pending markers:\n%s", plainTree(m))
	}
	send(m, "A")
	if _, ok := drawn(m, idAC3); ok {
		t.Errorf("A off kept the per-story choice:\n%s", plainTree(m))
	}
}

func TestAWhileAllOn(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 100, 20)
	send(m, "A")
	before := plainTree(m)
	send(m, "a")
	if m.msg != "A shows everything; press A to go back" || m.msgWarn {
		t.Errorf("msg = %q warn %t", m.msg, m.msgWarn)
	}
	if plainTree(m) != before {
		t.Errorf("a changed the tree while A is on")
	}
}

func TestEscKeepsShownAndAll(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 100, 20)
	cursorTo(t, m, idAB1, "")
	send(m, "a", "space", "esc")
	if len(m.marked) != 0 {
		t.Errorf("esc left marks: %v", m.marked)
	}
	if _, ok := drawn(m, idAC3); !ok {
		t.Errorf("esc hid ac3:\n%s", plainTree(m))
	}
}

// A story that came while its place was out of sight was never drawn, but was
// open in this session like any other. The filter is still being typed: one that
// was applied hides closed tasks when it ends.
func TestStoryClosedOutOfSightKeepsItsRow(t *testing.T) {
	t.Parallel()
	came := func(s task.Status) *task.Board {
		return board(t, append(standardSpecs(), taskSpec{id: "late1", alias: "la1", title: "Came late", cat: "tooling", ord: "x", status: s})...)
	}
	tooling := func(m *Model) string { return m.src.Board().Tasks[idCJ5].CatID }
	for name, hide := range map[string]struct{ in, out func(m *Model) }{
		"folded":   {func(m *Model) { m.fold(tooling(m), true) }, func(m *Model) { m.fold(tooling(m), false) }},
		"filtered": {func(m *Model) { send(m, "/"); typed(m, "revoke") }, func(m *Model) { send(m, "esc") }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := watched(standardBoard(t), came(task.StatusPending), came(task.StatusDone))
			m := sized(New(src, Options{}), 100, 30)
			hide.in(m)
			m.Update(changedMsg{})
			if _, ok := drawn(m, "late1"); ok {
				t.Fatal("the new story is in sight")
			}
			m.Update(changedMsg{})
			hide.out(m)
			if _, ok := drawn(m, "late1"); !ok {
				t.Errorf("the story has no row:\n%s", plainTree(m))
			}
		})
	}
}

// a on a folded header shows a story that closed there unseen; it does not
// take it for one on screen and hide it.
func TestShowingClosedInAFoldedCategoryShowsTheUnseen(t *testing.T) {
	t.Parallel()
	came := func(s task.Status) *task.Board {
		return board(t, append(standardSpecs(), taskSpec{id: "late1", alias: "la1", title: "Came late", cat: "tooling", ord: "x", status: s})...)
	}
	m := sized(New(watched(standardBoard(t), came(task.StatusPending), came(task.StatusDone)), Options{}), 100, 30)
	cat := m.src.Board().Tasks[idCJ5].CatID
	m.fold(cat, true)
	m.Update(changedMsg{})
	m.Update(changedMsg{})
	m.moveTo(m.find(lineKey{cat: cat}))
	send(m, "a")
	m.fold(cat, false)
	if _, ok := drawn(m, "late1"); !ok {
		t.Errorf("the story has no row:\n%s", plainTree(m))
	}
}
