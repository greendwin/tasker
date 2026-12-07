package tui

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

const (
	idNewer = "9nw0000000000000000000000000000000000nw0"
	idBad   = "8bd0000000000000000000000000000000000bd0"
)

func newerBoard(t *testing.T) *task.Board {
	return stubBoard(t, task.Unreadable{ID: idNewer, Newer: true})
}

func TestStatusBarShowsUnreadableCount(t *testing.T) {
	src := source(newerBoard(t))
	m := sized(New(src, Options{Color: true}), 80, 14)
	right, _ := m.statusRight()
	if want := m.styles().Warn("1 task needs a newer tasker"); right != want {
		t.Errorf("statusRight = %q, want %q", right, want)
	}

	m.msg = "hello"
	if right, _ := m.statusRight(); !strings.Contains(right, "hello") {
		t.Errorf("message does not win: %q", right)
	}
	m.msg, m.status = "", "reload failed: boom"
	if right, _ := m.statusRight(); !strings.Contains(right, "reload failed") {
		t.Errorf("reload error does not win: %q", right)
	}
	m.status = ""

	// It wins over the repairs count.
	src.boards[0].Repairs = []task.Repair{{TaskID: idAB1}}
	if right, _ := m.statusRight(); !strings.Contains(right, "needs a newer tasker") {
		t.Errorf("repairs count wins: %q", right)
	}
}

func TestStatusBarOnlyDamaged(t *testing.T) {
	m := sized(New(source(stubBoard(t, task.Unreadable{ID: idBad})), Options{}), 80, 14)
	if right, _ := m.statusRight(); !strings.Contains(right, "1 cannot be read") {
		t.Errorf("statusRight = %q", right)
	}
}

func TestUnreadableGroupIsNotACategory(t *testing.T) {
	const want = "needs a newer tasker is not a category"
	for _, key := range []string{"e", "J", "K"} {
		src := source(newerBoard(t))
		m := sized(New(src, Options{}), 80, 20)
		cursorTo(t, m, "", task.UnreadableGroup)
		send(m, key)
		if m.mode != modeNormal {
			t.Errorf("%s opened a prompt", key)
		}
		wantCalls(t, src)
		if m.msg != want || !m.msgWarn {
			t.Errorf("%s: status = %q warn=%t", key, m.msg, m.msgWarn)
		}
	}

	// A category's J never swaps it with the group.
	src := source(newerBoard(t))
	m := sized(New(src, Options{}), 80, 20)
	send(m, "home", "J")
	wantCalls(t, src)

	// Moving a story into it is refused before any write.
	src = source(newerBoard(t))
	m = sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, idAB1, "")
	send(m, "#")
	for _, r := range task.UnreadableGroup {
		send(m, string(r))
	}
	send(m, "enter")
	wantCalls(t, src)
	if m.msg != want {
		t.Errorf("move into group: status = %q", m.msg)
	}
}

func TestStubRowRefusesActions(t *testing.T) {
	for _, keys := range [][]string{{"d"}, {"s"}, {"J"}, {"K"}, {"m", "e", "enter"}} {
		src := source(newerBoard(t))
		m := sized(New(src, Options{}), 80, 20)
		cursorTo(t, m, idNewer, "")
		send(m, keys...)
		wantCalls(t, src)
		if want := idNewer[:7] + " needs a newer tasker"; m.msg != want {
			t.Errorf("%v: status = %q, want %q", keys, m.msg, want)
		}
	}
}

func TestEditOfStubRowIsRefusedBeforeTheEditor(t *testing.T) {
	src := source(newerBoard(t))
	m := sized(New(src, Options{Editor: []string{"false"}}), 80, 20)
	cursorTo(t, m, idNewer, "")
	if cmd := send(m, "E"); cmd != nil {
		t.Error("E on a stub started the editor")
	}
	if want := idNewer[:7] + " needs a newer tasker"; m.msg != want {
		t.Errorf("status = %q, want %q", m.msg, want)
	}
}

func TestBatchWithAStubIsRefused(t *testing.T) {
	src := source(newerBoard(t))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, idAB1, "")
	send(m, "space")
	cursorTo(t, m, idNewer, "")
	send(m, "space", "d")
	wantCalls(t, src)
	if !strings.Contains(m.msg, "needs a newer tasker") {
		t.Errorf("status = %q", m.msg)
	}
	if tk := src.Board().Tasks[idAB1]; tk.Status != task.StatusPending {
		t.Errorf("readable task changed: %v", tk.Status)
	}
}
