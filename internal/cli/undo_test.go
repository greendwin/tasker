package cli

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
	"github.com/greendwin/tasker/internal/tui"
)

// undoBoard is the TUI over a real App, with these rows:
//
//	0 backend
//	1   Auth
//	2     Login     in progress
//	3     Tokens
//	4       Revoke
//	5 tooling
//	6   Lint
//	7 (uncategorized)
//	8   Loose
type undoBoard struct {
	t   *testing.T
	dir string
	s   tuiSource
	m   *tui.Model
	cmd tea.Cmd // what the last key press returned
}

func newUndoBoard(t *testing.T) *undoBoard {
	t.Helper()
	return newUndoBoardOver(t, app.Open)
}

// newUndoBoardOver is newUndoBoard with the App that open returns.
func newUndoBoardOver(t *testing.T, open func(dir string) (*app.App, error)) *undoBoard {
	t.Helper()
	dir := testrepo.New(t)
	a, err := open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	s := tuiSource{a}
	create := func(title, parent, cat string) string {
		created, _, err := s.Create(title, parent, "about "+title, cat)
		if err != nil {
			t.Fatal(err)
		}
		return created.ID
	}
	for _, name := range []string{"backend", "tooling"} {
		if _, err := a.NewCategory(name); err != nil {
			t.Fatal(err)
		}
	}
	auth := create("Auth", "", "backend")
	login := create("Login", auth, "")
	create("Revoke", create("Tokens", auth, ""), "")
	create("Lint", "", "tooling")
	create("Loose", "", "")
	if _, err := s.SetStatuses([]string{login}, task.StatusInProgress, false); err != nil {
		t.Fatal(err)
	}

	// An editor every system with git has: it writes a line to the file.
	editor := []string{"git", "-C", dir, "log", "-1", "--format=tformat:hi", "refs/tasker/data", "--output"}
	clipboard := func() ([]attachment.Prepared, error) {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 3, 2))); err != nil {
			return nil, err
		}
		img, err := attachment.Prepare(buf.Bytes(), "", false)
		return []attachment.Prepared{img}, err
	}
	b := &undoBoard{t: t, dir: dir, s: s, m: tui.New(s, tui.Options{Editor: editor, ReadClipboard: clipboard})}
	b.m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	return b
}

// ref is the reference of the task with title.
func (b *undoBoard) ref(title string) string {
	b.t.Helper()
	return render.HeaderRef(b.s.Board().Tasks[b.id(title)])
}

func (b *undoBoard) id(title string) string {
	b.t.Helper()
	for id, t := range b.s.Board().Tasks {
		if t.Title == title {
			return id
		}
	}
	b.t.Fatalf("no task %q", title)
	return ""
}

// at puts the cursor on a row of the board as it was made.
func (b *undoBoard) at(row int) {
	b.press("g")
	b.press(strings.Repeat("j", row))
}

// press types each character of keys.
func (b *undoBoard) press(keys string) {
	b.t.Helper()
	for _, r := range keys {
		b.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// again answers the question the last key press opened: it runs the command
// that wakes the model once the key counts, and presses key.
func (b *undoBoard) again(key string) {
	b.t.Helper()
	if b.cmd == nil {
		b.t.Fatalf("no question is open:\n%s", b.m.View().Content)
	}
	b.m.Update(b.cmd())
	b.press(key)
}

func (b *undoBoard) enter() { b.send(tea.KeyPressMsg{Code: tea.KeyEnter}) }

// answer empties the open prompt, types text into it and confirms.
func (b *undoBoard) answer(text string) {
	b.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	b.press(text)
	b.enter()
}

func (b *undoBoard) send(k tea.KeyPressMsg) {
	b.t.Helper()
	_, cmd := b.m.Update(k)
	b.cmd = cmd
	if cmd != nil && (k.Text == "n" || k.Text == "E") {
		b.runEditor(cmd)
	}
}

// runEditor runs the command that opens the editor, as the program would, and
// gives the model the message it ends with.
func (b *undoBoard) runEditor(cmd tea.Cmd) {
	b.t.Helper()
	p := tea.NewProgram(&editorRun{m: b.m, cmd: cmd}, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignalHandler())
	timer := time.AfterFunc(time.Minute, p.Kill)
	defer timer.Stop()
	if _, err := p.Run(); err != nil {
		b.t.Fatalf("editor: %v", err)
	}
}

// editorRun is a program that only runs cmd and hands its message to m.
type editorRun struct {
	m   *tui.Model
	cmd tea.Cmd
}

func (e *editorRun) Init() tea.Cmd  { return e.cmd }
func (e *editorRun) View() tea.View { return tea.NewView("") }
func (e *editorRun) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if fmt.Sprintf("%T", msg) != "tui.editedMsg" {
		return e, nil
	}
	e.m.Update(msg)
	return e, tea.Quit
}

// state is every task and category by id, as a new process reads them. The
// status before the current one is left out: an undo is a write like any other.
func (b *undoBoard) state() map[string]any {
	b.t.Helper()
	a, err := app.Open(b.dir)
	if err != nil {
		b.t.Fatal(err)
	}
	defer a.Close()
	if n := len(a.Board().Repairs); n != 0 {
		b.t.Errorf("the board needs %d repairs", n)
	}
	out := map[string]any{}
	for id, t := range a.Board().Tasks {
		c := *t
		if len(c.Labels) == 0 {
			c.Labels = nil
		}
		out[id] = c
	}
	for _, c := range a.Board().Categories {
		out[c.ID] = *c
	}
	return out
}

func (b *undoBoard) wantState(what string, want map[string]any) {
	b.t.Helper()
	got := b.state()
	for _, id := range slices.Sorted(maps.Keys(want)) {
		if !reflect.DeepEqual(got[id], want[id]) {
			b.t.Errorf("%s: %s = %+v, want %+v", what, id, got[id], want[id])
		}
	}
	if len(got) != len(want) {
		b.t.Errorf("%s: %d tasks and categories, want %d", what, len(got), len(want))
	}
}

func (b *undoBoard) wantShown(what, want string) {
	b.t.Helper()
	if v := b.m.View().Content; !strings.Contains(v, want) {
		b.t.Errorf("%s: the screen lacks %q:\n%s", what, want, v)
	}
}

// step presses key, u or U, for the command named subject, and expects want
// on the board and one commit made.
func (b *undoBoard) step(key, subject string, want map[string]any) {
	b.t.Helper()
	verb, did := "undo", "undid"
	if key == "U" {
		verb, did = "redo", "redid"
	}
	what := verb + " " + subject
	before := len(boardLog(b.t, b.dir))
	b.press(key)
	b.wantState(what, want)
	b.wantShown(what, did+": "+subject)
	log := boardLog(b.t, b.dir)
	if len(log) != before+1 || log[0] != "tasker: "+what {
		b.t.Errorf("%s: %d commits, the last %q", what, len(log)-before, log[0])
	}
}

// lastSubject is the subject of the board's last commit without "tasker: ".
func (b *undoBoard) lastSubject() string {
	b.t.Helper()
	return strings.TrimPrefix(boardLog(b.t, b.dir)[0], "tasker: ")
}

// TestUndoEveryAction takes back and makes again each writing action of the
// TUI, over a real board.
func TestUndoEveryAction(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		act  func(b *undoBoard)
	}{
		{"start", func(b *undoBoard) { b.at(4); b.press("s") }},
		{"start two", func(b *undoBoard) { b.at(6); b.press(" j s") }},
		{"review", func(b *undoBoard) { b.at(2); b.press("S") }},
		{"done", func(b *undoBoard) { b.at(2); b.press("d") }},
		{"done with subtasks", func(b *undoBoard) { b.at(1); b.press("d"); b.again("d") }},
		{"cancel", func(b *undoBoard) { b.at(3); b.press("x"); b.again("x") }},
		{"reset", func(b *undoBoard) { b.at(2); b.press("R") }},
		{"move under", func(b *undoBoard) { b.at(8); b.press("M"); b.answer(b.ref("Lint")) }},
		{"move to root", func(b *undoBoard) { b.at(3); b.press("M"); b.answer("") }},
		{"move to category", func(b *undoBoard) { b.at(8); b.press("#"); b.answer("tooling") }},
		{"move by hand", func(b *undoBoard) { b.at(8); b.press("mk"); b.enter() }},
		{"order", func(b *undoBoard) { b.at(2); b.press("mjh"); b.enter() }},
		{"order front", func(b *undoBoard) { b.at(3); b.press("mk"); b.enter() }},
		{"new", func(b *undoBoard) { b.at(1); b.press("c"); b.answer("hi") }},
		{"new under", func(b *undoBoard) { b.at(2); b.press("C"); b.answer("hi") }},
		{"edit", func(b *undoBoard) { b.at(6); b.press("e!"); b.enter() }},
		{"edit the description", func(b *undoBoard) {
			b.at(6)
			b.press("E")
			for _, t := range b.s.Board().Tasks {
				if t.Title == "Lint" && t.Description != "hi" {
					b.t.Errorf("description = %q, want the editor's", t.Description)
				}
			}
		}},
		{"cat new", func(b *undoBoard) { b.press("N"); b.answer("x") }},
		{"cat rename", func(b *undoBoard) { b.at(5); b.press("ex"); b.enter() }},
		{"cat order", func(b *undoBoard) { b.at(5); b.press("mk"); b.enter() }},
		{"todo", func(b *undoBoard) { b.at(6); b.press("t") }},
		{"labels", func(b *undoBoard) { b.at(6); b.press("L"); b.answer("one two") }},
		{"attach", func(b *undoBoard) { b.at(6); b.press("p"); b.m.Update(b.cmd()) }},
		{"new with a file", func(b *undoBoard) {
			b.at(2)
			b.press("Chi")
			b.send(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
			b.m.Update(b.cmd())
			b.enter()
			if n := len(b.s.Board().Tasks[b.id("hi")].Files); n != 1 {
				b.t.Errorf("the new task has %d files", n)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := newUndoBoard(t)
			before, commits := b.state(), len(boardLog(t, b.dir))
			tt.act(b)
			after := b.state()
			if n := len(boardLog(t, b.dir)); n != commits+1 || reflect.DeepEqual(before, after) {
				t.Fatalf("the action made %d commits, want 1 that changes the board:\n%s", n-commits, b.m.View().Content)
			}
			subject := b.lastSubject()
			b.step("u", subject, before)
			b.step("U", subject, after)
			b.step("u", subject, before)
		})
	}

	t.Run("comment", func(t *testing.T) {
		t.Parallel()
		b := newUndoBoard(t)
		commits := len(boardLog(t, b.dir))
		b.at(6)
		b.press("n")
		commented := b.state()
		if want := "comment " + b.ref("Lint"); b.lastSubject() != want {
			t.Fatalf("last commit = %q, want %q\n%s", b.lastSubject(), want, b.m.View().Content)
		}
		b.press("u")
		b.wantShown("undo", "nothing to undo")
		b.press("U")
		b.wantShown("redo", "nothing to redo")
		b.wantState("undo", commented)
		if n := len(boardLog(t, b.dir)); n != commits+1 {
			t.Errorf("%d commits, want the comment's alone", n-commits)
		}
	})
}

func TestUndoSeveralSteps(t *testing.T) {
	t.Parallel()
	t.Run("one-shot", func(t *testing.T) {
		t.Parallel()
		undoSeveralSteps(t, newUndoBoard(t))
	})
	// As tasker tui opens the board: its cache also follows the writes.
	t.Run("watching", func(t *testing.T) {
		t.Parallel()
		undoSeveralSteps(t, newUndoBoardOver(t, app.OpenWatching))
	})
}

func undoSeveralSteps(t *testing.T, b *undoBoard) {
	t.Helper()
	states := []map[string]any{b.state()}
	var subjects []string
	for _, act := range []func(){
		func() { b.at(2); b.press("C"); b.answer("hi") },
		func() { b.at(1); b.press("d"); b.again("d") },
		func() { b.at(0); b.press("mj"); b.enter() },
		func() { b.press("N"); b.answer("x") },
	} {
		act()
		states = append(states, b.state())
		subjects = append(subjects, b.lastSubject())
		if n := len(states); reflect.DeepEqual(states[n-1], states[n-2]) {
			t.Fatalf("action %d changed nothing:\n%s", n-1, b.m.View().Content)
		}
	}
	for i := len(subjects) - 1; i >= 0; i-- {
		b.step("u", subjects[i], states[i])
	}
	b.press("u")
	b.wantShown("one more", "nothing to undo")
	for i, subject := range subjects {
		b.step("U", subject, states[i+1])
	}
	b.press("U")
	b.wantShown("one more", "nothing to redo")
}

// Undoing a new task that got a subtask since asks, and then cancels both.
func TestUndoNewWithASubtask(t *testing.T) {
	t.Parallel()
	b := newUndoBoard(t)
	b.at(1)
	b.press("c")
	b.answer("hi")
	subject := b.lastSubject()

	other, err := app.Open(b.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.Create("theirs", b.ref("hi"), "", ""); err != nil {
		t.Fatal(err)
	}
	before := b.state()

	const question = "close 1 unfinished subtask too?"
	b.press("u")
	b.wantShown("undo", question)
	b.send(tea.KeyPressMsg{Code: tea.KeyEscape})
	b.wantState("cancelled", before)

	b.press("u")
	b.wantShown("undo again", question)
	b.again("u")
	b.wantShown("answered", "undid: "+subject+"; cancelled, it has subtasks")
	for _, task := range b.s.Board().Tasks {
		if closed := task.Status.Closed(); closed != (task.Title == "hi" || task.Title == "theirs") {
			t.Errorf("%s: closed = %v", task.Title, closed)
		}
	}
	b.step("U", subject, before)
}
