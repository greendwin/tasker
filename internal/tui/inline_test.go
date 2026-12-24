package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/editor"
)

// rowOf is the plain screen row that shows alias.
func rowOf(t *testing.T, m *Model, alias string) string {
	t.Helper()
	for _, l := range plainScreen(m) {
		if strings.Contains(l, alias+":") {
			return l
		}
	}
	t.Fatalf("no row shows %s", alias)
	return ""
}

func TestEditInPlaceSaves(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	before := rowOf(t, m, "ad7")
	send(m, "e")
	if m.mode != modeEdit {
		t.Fatalf("mode %v, want modeEdit", m.mode)
	}
	row := rowOf(t, m, "ad7")
	at := m.plain[m.cursor].TitleAt
	if ansi.Truncate(row, at+2, "") != ansi.Truncate(before, at+2, "") || !strings.Contains(row, "Implement JWT tokens") {
		t.Errorf("edited row %q, was %q", row, before)
	}
	if strings.Contains(row, "(+") {
		t.Errorf("edited row keeps annotations: %q", row)
	}
	if !strings.HasPrefix(strings.TrimRight(statusLine(m), " "), "[EDIT]  enter save") {
		t.Errorf("status bar %q", statusLine(m))
	}
	send(m, "end", "!", "enter")
	wantCalls(t, src, `Edit `+idAD7+` title="Implement JWT tokens!"`)
	if m.mode != modeNormal || m.edit != nil {
		t.Errorf("mode %v after enter", m.mode)
	}
}

func TestEditUnchangedWritesNothing(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "enter")
	wantCalls(t, src)
	if m.mode != modeNormal {
		t.Errorf("mode %v", m.mode)
	}
}

func TestEditEmptyRefused(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "ctrl+u", "enter")
	wantCalls(t, src)
	if m.mode != modeEdit || m.msg != "a task title cannot be empty" || !m.msgWarn {
		t.Errorf("mode %v msg %q warn %v", m.mode, m.msg, m.msgWarn)
	}
	send(m, " ", "enter")
	wantCalls(t, src)
	if m.mode != modeEdit {
		t.Error("a blank title was taken")
	}
}

func TestEditEscCancels(t *testing.T) {
	for _, k := range []string{"esc", "ctrl+c"} {
		src := source(standardBoard(t))
		m := sized(New(src, Options{}), 80, 14)
		cursorTo(t, m, idAD7, "")
		send(m, "e", "x", k, k)
		wantCalls(t, src)
		if m.mode != modeNormal || m.edit != nil {
			t.Errorf("%s: mode %v", k, m.mode)
		}
		if row := rowOf(t, m, "ad7"); !strings.Contains(row, "Implement JWT tokens") || strings.Contains(row, "tokensx") {
			t.Errorf("%s: row %q", k, row)
		}
	}
}

func TestEditKeysAreText(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e")
	typeText(m, "qjd")
	if cmd := send(m, "enter"); cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("q quit")
		}
	}
	wantCalls(t, src, `Edit `+idAD7+` title="Implement JWT tokensqjd"`)
}

func TestEditCtrlEOpensEditorSeeded(t *testing.T) {
	src := source(standardBoard(t))
	f := &fakeEditor{}
	m := editorModel(t, src, f)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "ctrl+u")
	typeText(m, "New")
	cmd := send(m, "ctrl+e")
	if m.mode != modeNormal {
		t.Errorf("mode %v once the editor started", m.mode)
	}
	f.saved = editor.TaskText("New", "Sign with RS256 and rotate keys.")
	edited(t, m, cmd)
	if want := editor.TaskText("New", "Sign with RS256 and rotate keys."); f.before != want {
		t.Errorf("file held %q, want %q", f.before, want)
	}
	wantCalls(t, src, `Edit `+idAD7+` title="New"`)
}

func TestEditCtrlEWithoutEditorKeepsTheBox(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "!", "ctrl+e")
	if m.mode != modeEdit || m.edit.line.String() != "Implement JWT tokens!" {
		t.Errorf("mode %v", m.mode)
	}
}

func TestEditCtrlEOnCategoryDoesNothing(t *testing.T) {
	src := source(standardBoard(t))
	f := &fakeEditor{}
	m := editorModel(t, src, f)
	cursorTo(t, m, "", "legacy:tooling")
	send(m, "e")
	if cmd := send(m, "ctrl+e"); cmd != nil || f.path != "" {
		t.Error("ctrl+e on a category started the editor")
	}
	if m.mode != modeEdit {
		t.Errorf("mode %v", m.mode)
	}
}

func TestRenameCategoryInPlace(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, "", "legacy:backend")
	send(m, "e")
	if m.mode != modeEdit || !strings.Contains(plainScreen(m)[0], "backend") {
		t.Fatalf("mode %v, row %q", m.mode, plainScreen(m)[0])
	}
	send(m, "ctrl+u")
	typeText(m, "api")
	send(m, "enter")
	wantCalls(t, src, `RenameCategory legacy:backend "api"`)

	cursorTo(t, m, "", "")
	send(m, "e")
	if m.mode != modeNormal || m.msg != notACategoryMsg("") || !m.msgWarn {
		t.Errorf("uncategorized: mode %v msg %q", m.mode, m.msg)
	}
}

func TestEditTargetVanishes(t *testing.T) {
	var gone []taskSpec
	for _, s := range standardSpecs() {
		if s.id != idAD7 {
			gone = append(gone, s)
		}
	}
	src := watched(standardBoard(t), board(t, gone...))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "x")
	m.Update(changedMsg{})
	if m.msg != "nothing saved: the task left the view" || !m.msgWarn {
		t.Errorf("msg %q", m.msg)
	}
	// Keys still being typed must not act on the row that took its place.
	send(m, "s", "d", "x", "c", "m", "e")
	wantCalls(t, src)
	if m.mode != modeEdit || m.msg != "nothing saved: the task left the view" {
		t.Errorf("mode %v msg %q while keys were swallowed", m.mode, m.msg)
	}
	if got, want := m.hintText(200), "enter esc close"; got != want {
		t.Errorf("hints %q after the row left, want %q", got, want)
	}
	send(m, "enter")
	wantCalls(t, src)
	if m.mode != modeNormal || m.edit != nil {
		t.Errorf("mode %v after enter", m.mode)
	}
}

func TestEditTargetCategoryVanishes(t *testing.T) {
	src := watched(standardBoard(t), deletedElsewhere(t, idCJ5))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, "", "legacy:tooling")
	send(m, "e", "x")
	m.Update(changedMsg{})
	if m.msg != "nothing saved: the category left the view" {
		t.Errorf("mode %v msg %q", m.mode, m.msg)
	}
}

func TestEditSurvivesReload(t *testing.T) {
	other := standardSpecs()
	for i := range other {
		if other[i].id == idAD7 {
			other[i].title = "Other"
		}
	}
	src := watched(standardBoard(t), board(t, other...))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "!")
	m.Update(changedMsg{})
	if m.mode != modeEdit || m.edit.line.String() != "Implement JWT tokens!" {
		t.Fatalf("after reload: mode %v", m.mode)
	}
	send(m, "enter")
	wantCalls(t, src, `Edit `+idAD7+` title="Implement JWT tokens!"`)
}

func TestEditNarrowWideTitle(t *testing.T) {
	specs := standardSpecs()
	for i := range specs {
		if specs[i].id == idAD7 {
			specs[i].title = "漢字漢字漢字漢字漢字漢字"
		}
	}
	for _, color := range []bool{false, true} {
		m := sized(New(source(board(t, specs...)), Options{Color: color}), 20, 14)
		cursorTo(t, m, idAD7, "")
		send(m, "e", "home")
		for i, l := range strings.Split(m.screen(), "\n") {
			if w := ansi.StringWidth(l); w > 20 {
				t.Errorf("color %v line %d width %d: %q", color, i, w, l)
			}
		}
		if !strings.Contains(rowOf(t, m, "ad7"), "漢") {
			t.Errorf("color %v: edited row %q", color, rowOf(t, m, "ad7"))
		}
		send(m, "end")
		if row := m.screen(); !strings.Contains(row, reverseOff+" "+reverseOn) {
			t.Errorf("color %v: no cursor cell at the end", color)
		}
	}
}

func TestEditPaste(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "home")
	m.Update(tea.PasteMsg{Content: "a\nb"})
	if got := m.edit.line.String(); !strings.HasPrefix(got, "a b") {
		t.Errorf("text %q", got)
	}
}

func TestEditUnchangedFilteredTitleWritesNothing(t *testing.T) {
	specs := standardSpecs()
	for i := range specs {
		if specs[i].id == idZZ1 {
			specs[i].title = "Loose\tends"
		}
	}
	src := source(board(t, specs...))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idZZ1, "")
	send(m, "e", "enter")
	wantCalls(t, src)
}

func TestEditEscKeepsChangedTitle(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "x", "esc")
	if m.mode != modeEdit || m.msg != discardHint {
		t.Fatalf("mode %v msg %q, want an armed edit", m.mode, m.msg)
	}
	if row := rowOf(t, m, "ad7"); !strings.Contains(row, "tokensx") {
		t.Errorf("row %q lost the typed text", row)
	}
	send(m, "esc")
	if m.mode != modeNormal || m.edit != nil {
		t.Errorf("second esc: mode %v", m.mode)
	}
	wantCalls(t, src)
	if row := rowOf(t, m, "ad7"); strings.Contains(row, "tokensx") {
		t.Errorf("row %q kept the discarded text", row)
	}
}

func TestEditEscAfterTypingArmsAgainAndUnchangedClosesAtOnce(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "esc")
	if m.mode != modeNormal {
		t.Errorf("unchanged edit: mode %v", m.mode)
	}
	send(m, "e", "x", "esc", "y", "esc")
	if m.mode != modeEdit {
		t.Errorf("typing left the discard pending: mode %v", m.mode)
	}
	m.Update(tea.PasteMsg{Content: "z"})
	send(m, "esc")
	if m.mode != modeEdit {
		t.Errorf("a paste left the discard pending: mode %v", m.mode)
	}
	wantCalls(t, src)
}

func TestEditPasteClearsThePendingDiscard(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "x", "esc")
	if got := statusRow(m); !strings.HasSuffix(got, discardHint) {
		t.Fatalf("status %q, want %q", got, discardHint)
	}
	m.Update(tea.PasteMsg{Content: "y"})
	if got := statusRow(m); strings.HasSuffix(got, discardHint) {
		t.Error("the paste left the discard hint up")
	}
	send(m, "esc")
	if m.mode != modeEdit {
		t.Error("a single esc after the paste discarded; it should only arm again")
	}
	send(m, "esc")
	if m.mode != modeNormal {
		t.Error("the second esc did not discard")
	}
}

func TestEditCtrlCArmsThenDiscards(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "e", "x", "ctrl+c")
	if m.mode != modeEdit || !strings.HasSuffix(m.edit.line.String(), "x") {
		t.Fatalf("mode %v, text %q: want the box open with its text", m.mode, m.edit.line.String())
	}
	if got := statusRow(m); !strings.HasSuffix(got, discardHint) {
		t.Errorf("status %q, want %q", got, discardHint)
	}
	send(m, "ctrl+c")
	if m.mode != modeNormal {
		t.Error("the second ctrl+c did not close the box")
	}
}

func TestRenameCategoryDoubleEscDiscards(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, "", "legacy:backend")
	send(m, "e", "x", "esc")
	if m.mode != modeEdit || !strings.HasSuffix(statusRow(m), discardHint) {
		t.Fatalf("mode %v, status %q: want the box open and armed", m.mode, statusRow(m))
	}
	send(m, "esc")
	if m.mode != modeNormal {
		t.Error("the second esc did not close the box")
	}
	wantCalls(t, src)
}

func TestEnterEditsTitle(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	cursorTo(t, m, idCJ5, "")
	send(m, "enter")
	if m.mode != modeEdit || m.edit == nil || m.edit.id != idCJ5 {
		t.Fatalf("mode %v, edit %+v", m.mode, m.edit)
	}
}

func TestEnterRenamesCategory(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 12)
	cursorTo(t, m, "", "legacy:backend")
	send(m, "enter")
	if m.mode != modeEdit || m.edit == nil || m.edit.cat != "legacy:backend" {
		t.Fatalf("mode %v, edit %+v", m.mode, m.edit)
	}
	send(m, "esc", "esc")
	cursorTo(t, m, "", "")
	send(m, "enter")
	if m.mode != modeNormal || m.msg != notACategoryMsg("") || !m.msgWarn {
		t.Errorf("uncategorized: mode %v msg %q", m.mode, m.msg)
	}
}
