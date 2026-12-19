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

func TestKeptRowSurvivesFoldAndToggles(t *testing.T) {
	done := board(t, specsWith(map[string]task.Status{idAF9: task.StatusDone})...)
	m := sized(New(source(standardBoard(t), done), Options{}), 100, 20)
	m.Update(changedMsg{})
	check := func(step string) {
		t.Helper()
		if _, ok := drawn(m, idAF9); !ok {
			t.Fatalf("after %s af9 gone:\n%s", step, plainTree(m))
		}
	}
	cursorTo(t, m, "", "legacy:backend")
	send(m, "h", "l")
	check("fold")
	send(m, "A", "A")
	check("A twice")
	cursorTo(t, m, idAB1, "")
	send(m, "a", "a")
	check("a twice")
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
