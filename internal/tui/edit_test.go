package tui

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/editor"
)

// fakeEditor replaces the model's exec: it records the file the editor was
// given and what it held, writes saved there, and returns a Cmd yielding
// fn(err), as tea.ExecProcess would once the editor exited.
type fakeEditor struct {
	saved string
	err   error

	args   []string
	before string
	path   string
}

func (f *fakeEditor) exec(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
	f.args = c.Args
	f.path = c.Args[len(c.Args)-1]
	b, _ := os.ReadFile(f.path)
	f.before = string(b)
	if f.saved != "" {
		os.WriteFile(f.path, []byte(f.saved), 0o600)
	}
	return func() tea.Msg { return fn(f.err) }
}

// edited runs the command send returned and feeds its message to Update.
func edited(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command")
	}
	m.Update(cmd())
}

func editorModel(t *testing.T, src *fakeSource, f *fakeEditor) *Model {
	t.Helper()
	m := sized(New(src, Options{Editor: []string{"ed"}}), 80, 14)
	m.exec = f.exec
	return m
}

func TestEditTaskWritesWhatWasSaved(t *testing.T) {
	src := source(standardBoard(t))
	f := &fakeEditor{saved: "\uFEFF# New title\r\n\r\nNew text\r\nline 2\r\n"}
	m := editorModel(t, src, f)
	cursorTo(t, m, idAD7, "")
	edited(t, m, send(m, "E"))
	if len(f.args) != 2 || f.args[0] != "ed" {
		t.Errorf("args = %q", f.args)
	}
	if f.before != "# Implement JWT tokens\n\nSign with RS256 and rotate keys." {
		t.Errorf("file held %q", f.before)
	}
	wantCalls(t, src, `Edit `+idAD7+` title="New title" desc="New text\nline 2"`)
	if _, err := os.Stat(f.path); !os.IsNotExist(err) {
		t.Errorf("temp file still there: %v", err)
	}
}

func TestEditorUnchangedWritesNothing(t *testing.T) {
	src := source(standardBoard(t))
	f := &fakeEditor{saved: "# Implement JWT tokens\n\nSign with RS256 and rotate keys.\n"}
	m := editorModel(t, src, f)
	cursorTo(t, m, idAD7, "")
	edited(t, m, send(m, "E"))
	wantCalls(t, src)
	if _, err := os.Stat(f.path); !os.IsNotExist(err) {
		t.Errorf("temp file still there: %v", err)
	}
}

func TestEditTaskWithoutTitleLineEditsOnlyDescription(t *testing.T) {
	src := source(standardBoard(t))
	f := &fakeEditor{saved: "Just body"}
	m := editorModel(t, src, f)
	cursorTo(t, m, idAD7, "")
	edited(t, m, send(m, "E"))
	wantCalls(t, src, `Edit `+idAD7+` desc="Just body"`)
}

func TestEditorFailureWritesNothing(t *testing.T) {
	src := source(standardBoard(t))
	f := &fakeEditor{saved: "changed", err: errors.New("exit status 1")}
	m := editorModel(t, src, f)
	cursorTo(t, m, idAD7, "")
	edited(t, m, send(m, "E"))
	wantCalls(t, src)
	if row := statusRow(m); !strings.HasSuffix(row, "editor failed: exit status 1") {
		t.Errorf("status = %q", row)
	}
	if _, err := os.Stat(f.path); !os.IsNotExist(err) {
		t.Errorf("temp file still there: %v", err)
	}
}

func TestNoEditorSaysWhy(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{EditorErr: errors.New("tasker: cannot find an editor: x")}), 80, 14)
	cursorTo(t, m, idAD7, "")
	if cmd := send(m, "E"); cmd != nil {
		t.Error("E ran something without an editor")
	}
	if row := statusRow(m); !strings.HasSuffix(row, "cannot find an editor: x") {
		t.Errorf("status = %q", row)
	}
	send(m, "c", "ctrl+e")
	if row := statusRow(m); !strings.HasSuffix(row, "cannot find an editor: x") {
		t.Errorf("status after ctrl+e = %q", row)
	}
}

// ctrl+e with no editor keeps the prompt open with what was typed, so the
// title is not lost; the error shows until the next key.
func TestCtrlEWithoutAnEditorKeepsThePrompt(t *testing.T) {
	src := afterCreate(t, newSpec(idAB1, ""))
	m := sized(New(src, Options{EditorErr: errors.New("tasker: cannot find an editor: x")}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "c")
	typeText(m, "Draft")
	if cmd := send(m, "ctrl+e"); cmd != nil {
		t.Error("ctrl+e ran something without an editor")
	}
	if m.mode != modePrompt || m.prompt.line.String() != "Draft" {
		t.Fatalf("mode %v, prompt %+v: the prompt should stay open", m.mode, m.prompt)
	}
	if row := statusRow(m); row != "editor failed: cannot find an editor: x" {
		t.Errorf("status = %q", row)
	}
	send(m, "!")
	if row := statusRow(m); !strings.HasSuffix(row, ": Draft!") {
		t.Errorf("status after a key = %q", row)
	}
	send(m, "enter")
	wantCalls(t, src, `Create "Draft!" parent="`+idAB1+`" cat="" desc=""`)
}

func TestCreateInEditor(t *testing.T) {
	src := afterCreate(t, newSpec(idAB1, ""))
	f := &fakeEditor{saved: "# Real title\n\n\nBody line\n"}
	m := editorModel(t, src, f)
	cursorTo(t, m, idAD7, "")
	send(m, "c", "D", "r", "a", "f", "t")
	cmd := send(m, "ctrl+e")
	if m.mode != modeNormal {
		t.Errorf("mode = %v, the prompt should be closed", m.mode)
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

// The blank lines between title and description go, but the description's
// first line keeps its indent.
func TestCreateInEditorKeepsTheFirstLinesIndent(t *testing.T) {
	src := afterCreate(t, newSpec(idAB1, ""))
	f := &fakeEditor{saved: "# Title\n\n  \n\t\n    indented code\nmore\n"}
	m := editorModel(t, src, f)
	cursorTo(t, m, idAD7, "")
	send(m, "c")
	edited(t, m, send(m, "ctrl+e"))
	wantCalls(t, src, `Create "Title" parent="`+idAB1+`" cat="" desc="    indented code\nmore"`)
}

func TestCreateInEditorWithEmptyTitleCreatesNothing(t *testing.T) {
	src := afterCreate(t, newSpec(idAB1, ""))
	f := &fakeEditor{saved: "\n\n"}
	m := editorModel(t, src, f)
	cursorTo(t, m, idAD7, "")
	send(m, "c")
	edited(t, m, send(m, "ctrl+e"))
	wantCalls(t, src)
	if row := statusRow(m); !strings.HasSuffix(row, "nothing created: the title was empty") {
		t.Errorf("status = %q", row)
	}
}

// An editor that is not found shows the CLI's message, naming the editor and
// how to set one, not "editor failed".
func TestCtrlEEditorNotFoundSaysHowToSetOne(t *testing.T) {
	src := afterCreate(t, newSpec(idAB1, ""))
	m := sized(New(src, Options{EditorErr: &editor.NotFoundError{Name: "vi"}}), 200, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "c")
	typeText(m, "Draft")
	send(m, "ctrl+e")
	want := `editor "vi" not found; set one with git config --global core.editor "<command>" or the EDITOR variable`
	if row := statusRow(m); row != want {
		t.Errorf("status = %q, want %q", row, want)
	}
}
