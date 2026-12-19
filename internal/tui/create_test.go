package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

const idNW1 = "8nw1000000000000000000000000000000000nw1"

// afterCreate is a source whose second board is the standard one plus the
// task the write creates, which the fake's Create then returns.
func afterCreate(t *testing.T, created taskSpec) *fakeSource {
	t.Helper()
	specs := append(standardSpecs(), created)
	src := source(standardBoard(t), board(t, specs...))
	src.createdID = created.id
	return src
}

func newSpec(parent, cat string) taskSpec {
	return taskSpec{id: idNW1, alias: "nw1", title: "New story", parent: parent, ord: "z", cat: cat, status: task.StatusPending}
}

func TestCreateSiblingStoryKeepsTheCategory(t *testing.T) {
	src := afterCreate(t, newSpec("", "backend"))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAB1, "")
	send(m, "c")
	if row := statusRow(m); row != "new story:" {
		t.Errorf("prompt = %q", row)
	}
	send(m, "N", "e", "w", " ", "s", "t", "o", "r", "y", "enter")
	wantCalls(t, src, `Create "New story" parent="" cat="legacy:backend" desc=""`)
	if m.cursorLine().TaskID != idNW1 {
		t.Errorf("cursor on %+v, want the created task", m.cursorLine())
	}
	if m.mode != modeNormal {
		t.Errorf("mode = %v", m.mode)
	}
}

func TestCreateOnAHeaderUsesItsCategory(t *testing.T) {
	src := afterCreate(t, newSpec("", "tooling"))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, "", "legacy:tooling")
	send(m, "c", "t", "enter")
	wantCalls(t, src, `Create "t" parent="" cat="legacy:tooling" desc=""`)
}

func TestCreateSiblingTask(t *testing.T) {
	src := afterCreate(t, newSpec(idAB1, ""))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "c")
	if row := statusRow(m); row != "new task under ab1:" {
		t.Errorf("prompt = %q", row)
	}
	send(m, "t", "enter")
	wantCalls(t, src, `Create "t" parent="`+idAB1+`" cat="" desc=""`)
	if m.cursorLine().TaskID != idNW1 {
		t.Errorf("cursor on %+v, want the created task", m.cursorLine())
	}
}

func TestCreateChild(t *testing.T) {
	src := afterCreate(t, newSpec(idAE2, ""))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAE2, "")
	send(m, "C")
	if row := statusRow(m); row != "new task under ae2:" {
		t.Errorf("prompt = %q", row)
	}
	send(m, "t", "enter")
	wantCalls(t, src, `Create "t" parent="`+idAE2+`" cat="" desc=""`)
}

func TestCreateOnEmptyTree(t *testing.T) {
	src := source(board(t))
	m := sized(New(src, Options{}), 80, 6)
	send(m, "c", "t", "enter")
	wantCalls(t, src, `Create "t" parent="" cat="" desc=""`)
	src = source(board(t))
	m = sized(New(src, Options{}), 80, 6)
	send(m, "C")
	if m.mode != modeNormal {
		t.Errorf("C on an empty tree opened a prompt")
	}
}

func TestCreateWithAnEmptyTitleWritesNothing(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	send(m, "c", " ", "enter")
	wantCalls(t, src)
}

func TestCreateUnfoldsAFoldedCategory(t *testing.T) {
	src := afterCreate(t, newSpec("", "backend"))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, "", "legacy:backend")
	send(m, "left")
	if !m.folded["legacy:backend"] {
		t.Fatal("backend did not fold")
	}
	send(m, "c", "t", "enter")
	if m.folded["legacy:backend"] {
		t.Error("backend is still folded")
	}
	if m.cursorLine().TaskID != idNW1 {
		t.Errorf("cursor on %+v, want the created task", m.cursorLine())
	}
}

func TestCreateErrorShows(t *testing.T) {
	src := source(standardBoard(t))
	src.writeErr = errors.New("tasker: the write was refused\nhint")
	m := sized(New(src, Options{}), 100, 14)
	cursorTo(t, m, idAF9, "")
	send(m, "C", "t", "enter")
	if row := statusRow(m); !strings.Contains(row, "the write was refused; hint") || strings.Contains(row, "tasker:") {
		t.Errorf("status row = %q", row)
	}
}

func TestReclaimedAliasIsANotice(t *testing.T) {
	src := afterCreate(t, newSpec("", ""))
	src.reclaimedFrom = &task.Task{ID: idCJ5, Alias: "old"}
	m := sized(New(src, Options{}), 100, 14)
	send(m, "c", "t", "enter")
	if row := statusRow(m); !strings.Contains(row, "alias nw1 reclaimed from closed old") {
		t.Errorf("status row = %q", row)
	}
	send(m, "j")
	if row := statusRow(m); strings.Contains(row, "reclaimed") {
		t.Errorf("notice survived a key: %q", row)
	}
}

func TestEditTitlePrefills(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e")
	if m.edit == nil || m.edit.line.String() != "Implement JWT tokens" {
		t.Errorf("edit = %+v", m.edit)
	}
	send(m, "ctrl+u", "J", "W", "T", "enter")
	wantCalls(t, src, `Edit `+idAD7+` title="JWT"`)

	src = source(standardBoard(t))
	m = sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, "", "legacy:tooling")
	send(m, "e")
	if m.edit == nil || m.edit.line.String() != "tooling" {
		t.Errorf("e on a header: edit = %+v", m.edit)
	}
	send(m, "esc")
	cursorTo(t, m, "", "")
	send(m, "e")
	if m.mode != modeNormal {
		t.Error("e on the uncategorized header opened an edit")
	}
}
