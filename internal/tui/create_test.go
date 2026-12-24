package tui

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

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

// screenAfter is the raw screen row drawn just after the row of task id.
func screenAfter(t *testing.T, m *Model, id string) string {
	t.Helper()
	i := m.lineOf(id)
	if i < 0 {
		t.Fatalf("no line for %s", id)
	}
	rows := strings.Split(m.screen(), "\n")
	r := m.displayRow(i) - m.top + 1
	if r >= len(rows)-1 {
		t.Fatalf("no screen row after %s", id)
	}
	return rows[r]
}

// createRowAt reports whether row is the empty create row: reverse video,
// the gutter, indent spaces and the mark, then the box's cursor cell.
func createRowAt(row string, indent int) bool {
	return strings.HasPrefix(row, reverseOn+gutterPlain+strings.Repeat(" ", indent)+"**: "+reverseOff+" "+reverseOn)
}

func TestCreateOpensARowWhereTheTaskLands(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAB1, "")
	send(m, "C")
	if m.mode != modeEdit {
		t.Fatalf("C: mode = %v", m.mode)
	}
	// ab1's visible subtasks are ad7 and ae2, which holds af9: the row
	// follows the subtree, indented as a subtask of ab1.
	if row := screenAfter(t, m, idAF9); !createRowAt(row, 4) {
		t.Errorf("row after the subtasks = %q", row)
	}
	if row := statusRow(m); row != "[EDIT]  enter create  esc cancel  ctrl+e editor" {
		t.Errorf("status row = %q", row)
	}
	send(m, "esc")

	cursorTo(t, m, idAB1, "")
	send(m, "c")
	if row := screenAfter(t, m, idAF9); !createRowAt(row, 2) {
		t.Errorf("row after backend's last story = %q", row)
	}
	send(m, "esc")

	cursorTo(t, m, idAF9, "")
	send(m, "c")
	if row := screenAfter(t, m, idAF9); !createRowAt(row, 6) {
		t.Errorf("c on af9: row after it = %q", row)
	}
}

func TestCreateEnterCreates(t *testing.T) {
	src := afterCreate(t, newSpec(idAB1, ""))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAB1, "")
	send(m, "C", "F", "i", "x", "enter")
	wantCalls(t, src, `Create "Fix" parent="`+idAB1+`" cat="" desc=""`)
	if m.cursorLine().TaskID != idNW1 {
		t.Errorf("cursor on %+v, want the created task", m.cursorLine())
	}
	if m.mode != modeNormal || m.edit != nil {
		t.Errorf("mode = %v", m.mode)
	}
}

func TestCreateSiblingStoryKeepsTheCategory(t *testing.T) {
	src := afterCreate(t, newSpec("", "backend"))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAB1, "")
	send(m, "c")
	typeText(m, "New story")
	send(m, "enter")
	wantCalls(t, src, `Create "New story" parent="" cat="legacy:backend" desc=""`)
	if m.cursorLine().TaskID != idNW1 {
		t.Errorf("cursor on %+v, want the created task", m.cursorLine())
	}
}

func TestCreateOnAHeaderUsesItsCategory(t *testing.T) {
	src := afterCreate(t, newSpec("", "tooling"))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, "", "legacy:tooling")
	send(m, "c")
	if row := screenAfter(t, m, idCJ5); !createRowAt(row, 2) {
		t.Errorf("row after tooling's story = %q", row)
	}
	send(m, "t", "enter")
	wantCalls(t, src, `Create "t" parent="" cat="legacy:tooling" desc=""`)
}

func TestCreateSiblingTask(t *testing.T) {
	src := afterCreate(t, newSpec(idAB1, ""))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "c")
	if row := screenAfter(t, m, idAF9); !createRowAt(row, 4) {
		t.Errorf("row after ab1's subtasks = %q", row)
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
	send(m, "C", "t", "enter")
	wantCalls(t, src, `Create "t" parent="`+idAE2+`" cat="" desc=""`)
}

func TestCreateOnEmptyTree(t *testing.T) {
	src := source(board(t))
	m := sized(New(src, Options{}), 80, 6)
	send(m, "c")
	if row := strings.Split(m.screen(), "\n")[0]; !strings.HasPrefix(row, reverseOn+gutterPlain+"**: "+reverseOff+" "+reverseOn) {
		t.Errorf("first row = %q, want the create row", row)
	}
	send(m, "t", "enter")
	wantCalls(t, src, `Create "t" parent="" cat="" desc=""`)
	src = source(board(t))
	m = sized(New(src, Options{}), 80, 6)
	send(m, "C")
	if m.mode != modeNormal {
		t.Errorf("C on an empty tree opened a create row")
	}
}

func TestCreateEmptyTitleCreatesNothing(t *testing.T) {
	for _, keys := range [][]string{{"c", "enter"}, {"c", " ", "enter"}} {
		src := source(standardBoard(t))
		m := sized(New(src, Options{}), 80, 14)
		send(m, keys...)
		wantCalls(t, src)
		if m.mode != modeNormal {
			t.Errorf("%q: mode = %v", keys, m.mode)
		}
	}
}

func TestCreateEscKeepsTypedTitle(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAB1, "")
	send(m, "C", "a", "esc")
	if m.mode != modeEdit {
		t.Fatalf("mode = %v, want the row kept", m.mode)
	}
	if row := statusRow(m); !strings.HasSuffix(row, discardHint) {
		t.Errorf("status row = %q", row)
	}
	send(m, "esc")
	if m.mode != modeNormal {
		t.Errorf("second esc: mode = %v", m.mode)
	}
	wantCalls(t, src)
	if m.cursorLine().TaskID != idAB1 {
		t.Errorf("cursor on %+v, want ab1", m.cursorLine())
	}

	send(m, "C", "esc")
	if m.mode != modeNormal {
		t.Errorf("esc on an empty row: mode = %v", m.mode)
	}
	wantCalls(t, src)
}

func TestCreateParentLeftTheView(t *testing.T) {
	for name, c := range map[string]struct {
		cursor, key string
		gone        []string
		want        string
	}{
		"subtask": {idAE2, "C", []string{idAE2, idAF9}, createLeft},
		// A story's row has no parent: what left is its category's group.
		"story": {idCJ5, "c", []string{idCJ5}, createCategoryLeft},
		// With the last uncategorised story gone there is no group for the
		// row, and drawing it after the last category would read as a
		// story in that category.
		"uncategorized": {idZZ1, "c", []string{idZZ1}, createUncategorizedLeft},
	} {
		src := watched(standardBoard(t), deletedElsewhere(t, c.gone...))
		m := sized(New(src, Options{}), 80, 14)
		cursorTo(t, m, c.cursor, "")
		send(m, c.key, "x")
		m.Update(changedMsg{})
		if row := statusRow(m); !strings.HasSuffix(row, c.want) {
			t.Errorf("%s: status row = %q", name, row)
		}
		for _, row := range strings.Split(m.screen(), "\n") {
			if strings.Contains(row, reverseOff+" "+reverseOn) {
				t.Errorf("%s: the create row is still drawn: %q", name, row)
			}
		}
		send(m, "y")
		if row := statusRow(m); !strings.HasSuffix(row, c.want) {
			t.Errorf("%s: status row after a key = %q", name, row)
		}
		send(m, "enter")
		if m.mode != modeNormal {
			t.Errorf("%s: mode = %v after enter", name, m.mode)
		}
		wantCalls(t, src)
	}
}

func TestCreateInFoldedCategoryUnfoldsIt(t *testing.T) {
	src := afterCreate(t, newSpec("", "backend"))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, "", "legacy:backend")
	send(m, "left")
	if !m.folded["legacy:backend"] {
		t.Fatal("backend did not fold")
	}
	send(m, "c")
	if m.folded["legacy:backend"] {
		t.Error("backend is still folded")
	}
	if row := screenAfter(t, m, idAF9); !createRowAt(row, 2) {
		t.Errorf("row after backend's last story = %q", row)
	}
	send(m, "t", "enter")
	if m.cursorLine().TaskID != idNW1 {
		t.Errorf("cursor on %+v, want the created task", m.cursorLine())
	}
}

func TestCreateCtrlEOpensEditorWithTitle(t *testing.T) {
	src := afterCreate(t, newSpec(idAB1, ""))
	f := &fakeEditor{saved: "# Real title\n\n\nBody line\n"}
	m := editorModel(t, src, f)
	cursorTo(t, m, idAD7, "")
	send(m, "c", "D", "r", "a", "f", "t")
	cmd := send(m, "ctrl+e")
	if m.mode != modeNormal || m.edit != nil {
		t.Errorf("mode = %v, the create row should be closed", m.mode)
	}
	edited(t, m, cmd)
	if f.before != "# Draft\n\n" {
		t.Errorf("file held %q", f.before)
	}
	wantCalls(t, src, `Create "Real title" parent="`+idAB1+`" cat="" desc="Body line"`)
	if _, err := os.Stat(f.path); !os.IsNotExist(err) {
		t.Errorf("temp file still there: %v", err)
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

// enter on an empty create row says so, as the editor path does.
func TestCreateWithEmptyTitleSaysSo(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "c", "space", "enter")
	if m.mode != modeNormal {
		t.Fatalf("mode = %v", m.mode)
	}
	wantCalls(t, src)
	if row := statusRow(m); !strings.HasSuffix(row, createEmpty) {
		t.Errorf("status row = %q", row)
	}
}

// A reload that moves the parent elsewhere keeps the create row with it, and
// enter still creates under that parent.
func TestCreateRowFollowsAParentThatMoved(t *testing.T) {
	t.Parallel()
	var moved []taskSpec
	for _, s := range standardSpecs() {
		if s.id == idAE2 {
			s.parent = idCJ5
		}
		moved = append(moved, s)
	}
	src := watched(standardBoard(t), board(t, moved...))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAE2, "")
	send(m, "C", "x")
	m.Update(changedMsg{})
	if m.mode != modeEdit {
		t.Fatalf("mode = %v after the reload", m.mode)
	}
	// ae2 is now a subtask of cj5, its own subtree (af9) still follows it.
	if i, j := m.lineOf(idAE2), m.lineOf(idCJ5); i != j+1 {
		t.Fatalf("ae2 at line %d, cj5 at %d: the board did not move", i, j)
	}
	if row := screenAfter(t, m, idAF9); !strings.Contains(row, "x") || createRowAt(row, 6) {
		t.Errorf("row after af9 = %q, want the create row with its text", row)
	}
	send(m, "enter")
	wantCalls(t, src, `Create "x" parent="`+idAE2+`" cat="" desc=""`)
}

// A create that fails keeps its row open with the typed text, at its place,
// and shows the error; enter tries again.
func TestFailedCreateKeepsTheRow(t *testing.T) {
	t.Parallel()
	src := afterCreate(t, newSpec(idAF9, ""))
	src.writeErr = errors.New("tasker: disk full")
	m := sized(New(src, Options{}), 100, 14)
	cursorTo(t, m, idAF9, "")
	send(m, "C", "t", "x", "left", "enter")
	if m.mode != modeEdit || m.edit == nil || m.edit.create == nil || m.edit.line.String() != "tx" {
		t.Fatalf("mode %v edit %+v, want the create row open with its text", m.mode, m.edit)
	}
	if m.edit.line.pos != 1 {
		t.Errorf("box cursor at %d, want 1", m.edit.line.pos)
	}
	if row := statusRow(m); !strings.Contains(row, "disk full") {
		t.Errorf("status row = %q", row)
	}
	if row := ansi.Strip(screenAfter(t, m, idAF9)); !strings.Contains(row, "tx") {
		t.Errorf("row after af9 = %q, want the create row", row)
	}
	send(m, "enter")
	wantCalls(t, src,
		`Create "tx" parent="`+idAF9+`" cat="" desc=""`,
		`Create "tx" parent="`+idAF9+`" cat="" desc=""`)
	if m.mode != modeNormal || m.edit != nil || m.cursorLine().TaskID != idNW1 {
		t.Errorf("mode %v, cursor on %q after the retry", m.mode, m.cursorLine().TaskID)
	}
}

// A create whose task landed though the read-back failed closes its row:
// enter again would make a second task.
func TestCreateThatLandedClosesTheRow(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	src.createdOnFail = &task.Task{ID: idNW1, Alias: "nw1", Title: "t"}
	src.writeErr = errReadBack
	m := sized(New(src, Options{}), 160, 16)
	cursorTo(t, m, idAD7, "")
	send(m, "C", "t", "enter")
	if m.mode != modeNormal || m.edit != nil {
		t.Errorf("mode %v, want the row closed", m.mode)
	}
}

// A title edit or a rename that fails keeps the box open with the typed
// text; enter tries again, esc twice gives it up.
func TestFailedEditKeepsTheBox(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		id, cat, call string
	}{
		"title":  {id: idAD7, call: `Edit ` + idAD7 + ` title="JWT"`},
		"rename": {cat: "legacy:tooling", call: `RenameCategory legacy:tooling "JWT"`},
	} {
		src := source(standardBoard(t), standardBoard(t))
		src.writeErr = errors.New("tasker: disk full")
		m := sized(New(src, Options{}), 100, 14)
		cursorTo(t, m, c.id, c.cat)
		send(m, "e", "ctrl+u", "J", "W", "T", "enter")
		if m.mode != modeEdit || m.edit == nil || m.edit.line.String() != "JWT" {
			t.Fatalf("%s: mode %v edit %+v, want the box open with its text", name, m.mode, m.edit)
		}
		if row := statusRow(m); !strings.Contains(row, "disk full") {
			t.Errorf("%s: status row = %q", name, row)
		}
		send(m, "enter")
		wantCalls(t, src, c.call, c.call)
		if m.mode != modeNormal || m.edit != nil {
			t.Errorf("%s: mode %v after the retry", name, m.mode)
		}

		src = source(standardBoard(t))
		src.writeErr = errors.New("tasker: disk full")
		m = sized(New(src, Options{}), 100, 14)
		cursorTo(t, m, c.id, c.cat)
		send(m, "e", "ctrl+u", "J", "enter", "esc", "esc")
		if m.mode != modeNormal || m.edit != nil {
			t.Errorf("%s: mode %v after esc esc", name, m.mode)
		}
	}
}

// The box keeps at least half of a narrow row: the indent is cut first, then
// the mark.
func TestCreateRowOnANarrowWindow(t *testing.T) {
	open := func(w int) string {
		m := sized(New(source(standardBoard(t)), Options{}), w, 14)
		cursorTo(t, m, idAB1, "")
		send(m, "C", "a", "b", "c")
		return m.createLine(gutterPlain, w)
	}
	for rw, want := range map[int]string{
		20: "    **: abc",
		12: "  **: abc",
		8:  "**: abc",
		4:  "**",
	} {
		line := open(rw + len(gutterPlain))
		if got := strings.TrimPrefix(ansi.Strip(line), gutterPlain); !strings.HasPrefix(got, want) {
			t.Errorf("row of %d cells = %q, want prefix %q", rw, got, want)
		}
	}
	for w := 1; w <= 40; w++ {
		if line := open(w); ansi.StringWidth(line) != w {
			t.Errorf("window %d wide: row is %d cells: %q", w, ansi.StringWidth(line), line)
		}
	}
}
