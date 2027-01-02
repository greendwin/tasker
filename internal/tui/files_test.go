package tui

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/editor"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// fileRig is a model with a clipboard and a viewer of the test's.
type fileRig struct {
	*syncRig
	reads   int
	readErr error
	opened  [][]task.FileContent
	openErr error
	// pasted is what the paths in a paste hold; checks are the pastes looked at.
	pasted   map[string][]string
	clip     []attachment.Prepared // what the clipboard holds, instead of <n>.png
	pasteErr error
	checks   []string
}

// prepared is a file of the given name; a .png is an image.
func prepared(name string) attachment.Prepared {
	p := attachment.Prepared{Name: name}
	if strings.HasSuffix(name, ".png") {
		p.Format = "png"
	}
	return p
}

// newFileRig is a rig whose n-th read of the clipboard gives the file <n>.png.
func newFileRig(t *testing.T) *fileRig {
	t.Helper()
	r := &fileRig{syncRig: newSyncRig(t)}
	sized(r.Model, 240, 24)
	r.tick = func(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil }
	r.opts.ReadClipboard = func() ([]attachment.Prepared, error) {
		r.reads++
		if r.clip != nil {
			return r.clip, r.readErr
		}
		return []attachment.Prepared{prepared(fmt.Sprintf("%d.png", r.reads))}, r.readErr
	}
	r.opts.ReadPasted = func(text string) ([]attachment.Prepared, error) {
		r.checks = append(r.checks, text)
		if text == noFile {
			return nil, desktop.ErrNotHere
		}
		var imgs []attachment.Prepared
		for _, name := range r.pasted[text] {
			imgs = append(imgs, prepared(name))
		}
		if imgs != nil && r.pasteErr != nil {
			return nil, r.pasteErr
		}
		return imgs, nil
	}
	r.opts.OpenImages = func(files []task.FileContent) error {
		r.opened = append(r.opened, files)
		return r.openErr
	}
	return r
}

// withFiles puts files on the task ad7 and the cursor on it.
func (r *fileRig) withFiles(t *testing.T, files ...task.File) {
	t.Helper()
	specs := standardSpecs()
	for _, im := range files {
		specs[2].labels = append(specs[2].labels, im.Label())
	}
	r.src.boards = []*task.Board{board(t, specs...)}
	r.rebuild()
	cursorTo(t, r.Model, idAD7, "")
}

func testFile(number int, name string) task.File {
	return task.File{Number: number, Hash: strings.Repeat(fmt.Sprint(number), 40), Format: "png", Width: 30, Height: 20,
		Bytes: 2048, Added: time.Unix(5, 0), Name: name}
}

func (r *fileRig) wantCalls(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(r.src.calls, want) {
		t.Errorf("calls = %q, want %q", r.src.calls, want)
	}
	if len(r.src.outside) > 0 {
		t.Errorf("written outside a command: %q", r.src.outside)
	}
}

// warned reports whether the bar's result is a warning.
func (r *fileRig) warned() bool { return r.sync.result != nil && r.sync.result.Warn }

const readingClipboard = "reading the clipboard…"

func TestAttachKey(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"ctrl+v", "alt+v", "p"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			r := newFileRig(t)
			cursorTo(t, r.Model, idCJ5, "")
			send(r.Model, "space")
			cursorTo(t, r.Model, idAB1, "")
			cmd := send(r.Model, key)
			r.wantRight(t, readingClipboard)
			if r.reads != 0 {
				t.Error("the clipboard was read in the update loop")
			}
			r.wantCalls(t)
			r.drain(cmd)
			r.wantCalls(t, "AttachFiles "+idAB1+" [1.png]")
			r.wantRight(t, "image 1 attached to ab1/1ab1000")
			if got := r.src.summary.Message(); !strings.Contains(got, "attach ab1/1ab1000") {
				t.Errorf("commit message %q", got)
			}
			if !r.marked[idCJ5] {
				t.Error("the mark is gone")
			}
		})
	}
}

func TestAttachKeepsItsTask(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	cursorTo(t, r.Model, idAB1, "")
	cmd := send(r.Model, "p")
	send(r.Model, "j")
	r.wantRight(t, readingClipboard)
	r.drain(cmd)
	r.wantCalls(t, "AttachFiles "+idAB1+" [1.png]")
	if got := r.cursorLine().TaskID; got == idAB1 {
		t.Error("the attach moved the cursor back")
	}
}

func TestAttachTaskGone(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	cursorTo(t, r.Model, idCJ5, "")
	cmd := send(r.Model, "p")
	var left []taskSpec
	for _, s := range standardSpecs() {
		if s.id != idCJ5 {
			left = append(left, s)
		}
	}
	r.src.boards = []*task.Board{board(t, left...)}
	r.Update(changedMsg{})
	r.drain(cmd)
	r.wantCalls(t)
	r.wantRight(t, "image not attached: cj5/6cj5000 left the board")
	if !r.warned() {
		t.Error("not shown as a warning")
	}
}

func TestAttachWhileReading(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	cursorTo(t, r.Model, idAB1, "")
	cmd := send(r.Model, "p")
	if cmd == nil {
		t.Fatal("no read started")
	}
	if send(r.Model, "p") != nil {
		t.Error("a second read started beside the first")
	}
	_, second := r.Update(cmd())
	r.wantRight(t, readingClipboard)
	r.drain(second)
	r.wantCalls(t, "AttachFiles "+idAB1+" [1.png]", "AttachFiles "+idAB1+" [2.png]")
	r.wantRight(t, "image 1 attached to ab1/1ab1000 · image 2 attached to ab1/1ab1000")
}

func TestAttachErrors(t *testing.T) {
	t.Parallel()
	for _, err := range []error{desktop.ErrNothing, &desktop.NoClipboardError{Hint: "install xclip"}} {
		r := newFileRig(t)
		r.readErr = err
		cursorTo(t, r.Model, idAB1, "")
		cmd := send(r.Model, "p")
		send(r.Model, "p")
		r.drain(cmd)
		r.wantCalls(t)
		said := strings.TrimPrefix(err.Error(), "tasker: ")
		r.wantRight(t, said+" · "+said)
		if !r.warned() || r.reads != 2 {
			t.Errorf("warn %v, %d reads; want a warning after 2", r.warned(), r.reads)
		}
	}
}

func TestFileKeysRefuse(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"p", "o"} {
		r := newFileRig(t)
		cursorTo(t, r.Model, "", r.lines[0].Cat)
		if cmd := send(r.Model, key); cmd != nil || r.msg != "" {
			t.Errorf("%s on a header: command %v, bar %q", key, cmd != nil, r.msg)
		}

		stub := task.Unreadable{ID: "8ff0000000000000000000000000000000000ff0"}
		r.src.boards = []*task.Board{stubBoard(t, stub)}
		r.rebuild()
		cursorTo(t, r.Model, stub.ID, "")
		if cmd := send(r.Model, key); cmd != nil || !strings.Contains(r.msg, "cannot be read") && !strings.Contains(r.msg, "newer") {
			t.Errorf("%s on a stub: command %v, bar %q", key, cmd != nil, r.msg)
		}

		cursorTo(t, r.Model, idAB1, "")
		r.opts.ReadClipboard, r.opts.OpenImages = nil, nil
		if cmd := send(r.Model, key); cmd != nil || r.msg != "" || strings.Contains(statusLine(r.Model), "reading") {
			t.Errorf("%s switched off acted: %q", key, statusLine(r.Model))
		}
	}
}

// A file can be on the task although something failed after that.
func TestAttachedWithAnError(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.src.writeErr = fmt.Errorf("%w: disk full", task.ErrReadBack)
	cursorTo(t, r.Model, idAB1, "")
	r.drain(send(r.Model, "p"))
	said := strings.TrimPrefix(r.src.writeErr.Error(), "tasker: ")
	r.wantRight(t, "image 1 attached to ab1/1ab1000 · "+said)
	if !r.warned() || len(r.undos) != 1 {
		t.Errorf("warn %v, %d steps to undo", r.warned(), len(r.undos))
	}

	r = newFileRig(t)
	r.src.writeErr = errors.New("tasker: disk full")
	cursorTo(t, r.Model, idAB1, "")
	r.drain(send(r.Model, "p"))
	r.wantRight(t, "disk full")

	r = newFileRig(t)
	r.src.commandWarning = "a repair failed"
	cursorTo(t, r.Model, idAB1, "")
	r.drain(send(r.Model, "p"))
	r.wantRight(t, "image 1 attached to ab1/1ab1000 · a repair failed")
}

// What became of a file does not cover what the user is typing or answering.
func TestAttachResultWaits(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	cursorTo(t, r.Model, idAB1, "")
	cmd := send(r.Model, "p")
	send(r.Model, "L")
	if r.mode != modePrompt {
		t.Fatal("no prompt")
	}
	r.drain(cmd)
	r.wantCalls(t, "AttachFiles "+idAB1+" [1.png]")
	r.wantNoResult(t, "attached")
	r.at = r.at.Add(time.Minute)
	send(r.Model, "esc")
	r.wantRight(t, "image 1 attached to ab1/1ab1000")
}

// A sync that ends right after a file failed does not hide that, and the
// other way round.
func TestFileAndSyncResultsBothShow(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.readErr = desktop.ErrNothing
	cursorTo(t, r.Model, idAB1, "")
	send(r.Model, "f5")
	r.drain(send(r.Model, "p"))
	r.finish(SyncResult{Text: "synced"})
	r.wantRight(t, "the clipboard holds no file and no image · synced")
	if !r.warned() {
		t.Error("the warning became a notice")
	}
	r.at = r.at.Add(resultStays)
	r.drain(send(r.Model, "p"))
	r.wantRight(t, "the clipboard holds no file and no image")
}

// F5 does not throw away what became of a file before it was read.
func TestF5KeepsAnUnreadFileResult(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	cursorTo(t, r.Model, idAB1, "")
	r.src.writeErr = fmt.Errorf("%w: disk full", task.ErrReadBack)
	first := send(r.Model, "p")
	send(r.Model, "p")
	_, second := r.Update(first()) // its result waits behind the second read
	send(r.Model, "f5")
	r.drain(second)
	r.finish(SyncResult{Text: "synced"})
	failed := strings.TrimPrefix(r.src.writeErr.Error(), "tasker: ")
	r.wantRight(t, "image 1 attached to ab1/1ab1000 · "+failed+" · image 2 attached to ab1/1ab1000 · synced")

	r = newFileRig(t)
	r.readErr = desktop.ErrNothing
	cursorTo(t, r.Model, idAB1, "")
	r.drain(send(r.Model, "p"))
	send(r.Model, "f5")
	r.finish(SyncResult{Text: "synced"})
	r.wantRight(t, "the clipboard holds no file and no image · synced")

	// One that a message hid since it was read goes.
	r.setStatus("undid: something", false)
	r.at = r.at.Add(resultStays)
	send(r.Model, "f5")
	r.wantRight(t, "syncing…")
}

// A second F5 answers for the first one's result, read or not.
func TestF5DropsAnUnreadSyncResult(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	send(r.Model, "f5")
	r.finish(SyncResult{Text: "synced"})
	r.wantRight(t, "synced")
	send(r.Model, "f5")
	r.wantRight(t, "syncing…")
	r.finish(SyncResult{Text: "synced"})
	r.wantRight(t, "synced")

	// What a file says beside it stays, and nothing of the sync before.
	r = newFileRig(t)
	r.readErr = desktop.ErrNothing
	cursorTo(t, r.Model, idAB1, "")
	send(r.Model, "f5")
	r.drain(send(r.Model, "p"))
	r.finish(SyncResult{Text: "sync failed"})
	r.wantRight(t, "the clipboard holds no file and no image · sync failed")
	send(r.Model, "f5")
	r.wantRight(t, "the clipboard holds no file and no image")
	r.finish(SyncResult{Text: "synced"})
	r.wantRight(t, "the clipboard holds no file and no image · synced")
}

// The reason matters more than the name: at 80 columns there is hardly room for
// both.
func TestMissingFileKeepsItsReason(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a long name ", 12) + ".png"
	away := task.MissingFile{File: testFile(1, long), State: task.FileAway}
	cleaned := task.MissingFile{File: testFile(2, long), State: task.FileCleaned, Cleaned: cleanedOn}
	short := task.MissingFile{File: testFile(3, "b.png"), State: task.FileCleaned, Cleaned: cleanedOn}
	for _, c := range []struct {
		width   int
		missing []task.MissingFile
		want    string
	}{
		{80, []task.MissingFile{away}, "image 1: not on this machine; tasker sync gets it if the remote still has it"},
		{100, []task.MissingFile{away}, "image 1 a long name a long nam…: not on this machine; tasker sync gets it if the remote still has it"},
		{80, []task.MissingFile{cleaned}, "image 2 a long name a long name a long name a long name …: cleaned up 2026-12-31"},
		{80, []task.MissingFile{cleaned, short}, "image 2 a long na…: cleaned up 2026-12-31 · image 3 b.png: cleaned up 2026-12-31"},
	} {
		got := missingFiles(c.missing, c.width)
		if got != c.want || ansi.StringWidth(got) > c.width {
			t.Errorf("at %d: %q (%d wide), want %q", c.width, got, ansi.StringWidth(got), c.want)
		}
	}

	r := newFileRig(t)
	r.withFiles(t, testFile(1, long))
	r.src.away = map[string]task.FileState{testFile(1, long).Hash: task.FileAway}
	sized(r.Model, 80, 12)
	send(r.Model, "o")
	if s := statusLine(r.Model); !strings.Contains(s, "image 1: "+render.MissingReason(task.MissingFile{State: task.FileAway})) {
		t.Errorf("bar = %q, want the whole reason", s)
	}
}

// lateRig is a fileRig with a step c1, for a revert that asks about one
// subtask the first time.
func lateRig(t *testing.T) *fileRig {
	t.Helper()
	r := newFileRig(t)
	r.pasted = map[string][]string{onePath: {"a.png"}}
	cursorTo(t, r.Model, idAB1, "")
	send(r.Model, "s")
	r.src.calls = nil
	return r
}

func (r *fileRig) askOnRevert() {
	r.src.reverts = []fakeRevert{{err: fmt.Errorf("%w: %w", &task.OpenSubtasksError{Open: 1, New: []string{idAE2}}, app.ErrNeedsForce)}}
}

func (r *fileRig) wantQuestion(t *testing.T, badge string) {
	t.Helper()
	if got := statusRow(r.Model); r.mode != modeConfirm || !strings.HasPrefix(got, "["+badge+"]  close 1 unfinished subtask too?") {
		t.Fatalf("bar = %q, want the %s question", got, badge)
	}
}

// A file that lands while a question is open waits for the answer, which is
// for the step that was asked about.
func TestFileWaitsForTheUndoQuestion(t *testing.T) {
	t.Parallel()
	attached := "AttachFiles " + idAB1 + " [1.png]"
	ask := func(t *testing.T) *fileRig {
		t.Helper()
		r := lateRig(t)
		cmd := send(r.Model, "p")
		r.askOnRevert()
		send(r.Model, "u")
		r.drain(cmd)
		r.wantQuestion(t, "UNDO")
		return r
	}

	t.Run("yes", func(t *testing.T) {
		t.Parallel()
		r := ask(t)
		again(r.Model, "u")
		wantReverts(t, r.src, "c1", "c1 over 1")
		r.wantCalls(t, attached)
		if len(r.undos) != 1 || !strings.HasPrefix(r.undos[0].Subject, "attach") {
			t.Errorf("steps to undo = %+v, want the attach", r.undos)
		}
		if !strings.HasPrefix(r.msg, "undid: reset ") {
			t.Errorf("bar = %q", r.msg)
		}
		send(r.Model, "j")
		r.wantRight(t, "image 1 attached to ab1/1ab1000")
	})
	t.Run("asked again", func(t *testing.T) {
		t.Parallel()
		r := ask(t)
		r.askOnRevert()
		again(r.Model, "u")
		r.wantQuestion(t, "UNDO")
		r.wantCalls(t)
		again(r.Model, "u")
		wantReverts(t, r.src, "c1", "c1 over 1", "c1 over 1")
		r.wantCalls(t, attached)
	})
	t.Run("cancelled", func(t *testing.T) {
		t.Parallel()
		r := ask(t)
		send(r.Model, "esc")
		wantReverts(t, r.src, "c1")
		r.wantCalls(t, attached)
		r.wantRight(t, "image 1 attached to ab1/1ab1000")
	})
	t.Run("closed by a reload", func(t *testing.T) {
		t.Parallel()
		r := ask(t)
		r.src.boards = []*task.Board{deletedElsewhere(t, idAE2, idAF9)}
		r.Update(changedMsg{})
		wantMsg(t, r.Model, questionGone, true)
		r.wantCalls(t, attached)
	})
	t.Run("quit", func(t *testing.T) {
		t.Parallel()
		r := ask(t)
		send(r.Model, "ctrl+c")
		wantReverts(t, r.src, "c1")
		r.wantCalls(t, attached)
	})
}

func TestPastedFileWaitsForTheRedoQuestion(t *testing.T) {
	t.Parallel()
	r := lateRig(t)
	send(r.Model, "u")
	cursorTo(t, r.Model, idAB1, "")
	// Pasted twice: the second is only read once the first has landed.
	cmd := r.paste(onePath)
	r.paste(onePath)
	r.askOnRevert()
	send(r.Model, "U")
	r.drain(cmd)
	r.wantQuestion(t, "REDO")
	r.wantCalls(t)
	_, cmd = r.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	r.drain(cmd)
	attached := "AttachFiles " + idAB1 + " [a.png]"
	r.wantCalls(t, attached, attached)

	r = lateRig(t)
	send(r.Model, "u")
	cursorTo(t, r.Model, idAB1, "")
	cmd = r.paste(onePath)
	r.askOnRevert()
	send(r.Model, "U")
	r.drain(cmd)
	again(r.Model, "U")
	wantReverts(t, r.src, "c1", "c2", "c2 over 1")
	r.wantCalls(t, attached)
	if !strings.HasPrefix(r.msg, "redid: reset ") {
		t.Errorf("bar = %q", r.msg)
	}
}

// A status question is about tasks, not a step; the file waits all the same.
func TestFileWaitsForAStatusQuestion(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	cursorTo(t, r.Model, idAE2, "")
	cmd := send(r.Model, "p")
	send(r.Model, "d")
	if r.mode != modeConfirm {
		t.Fatal("no question")
	}
	r.drain(cmd)
	r.wantCalls(t)
	again(r.Model, "d")
	if n := len(r.src.calls); n != 2 || r.src.calls[1] != "AttachFiles "+idAE2+" [1.png]" {
		t.Errorf("calls = %q, want the answer, then the image", r.src.calls)
	}
}

// An editor can be left with a question open: its u was typed as it started.
func TestEditorTextWaitsForTheUndoQuestion(t *testing.T) {
	t.Parallel()
	r := lateRig(t)
	f, err := editor.NewFile("# Late")
	if err != nil {
		t.Fatal(err)
	}
	r.askOnRevert()
	send(r.Model, "u")
	r.Update(editedMsg{file: f, done: func(string) { r.showCreate(r.writeCreate(idAB1, "", "Late", "", nil)) }})
	r.wantCalls(t)
	again(r.Model, "u")
	wantReverts(t, r.src, "c1", "c1 over 1")
	r.wantCalls(t, `Create "Late" parent="`+idAB1+`" cat="" desc=""`)
}

func TestAttachUndo(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	cursorTo(t, r.Model, idAB1, "")
	r.drain(send(r.Model, "p"))
	send(r.Model, "u")
	if want := []string{"c1"}; !slices.Equal(r.src.reverted, want) {
		t.Errorf("reverted %q, want %q", r.src.reverted, want)
	}
	if !strings.HasPrefix(r.msg, "undid: attach ab1/1ab1000") {
		t.Errorf("bar = %q", r.msg)
	}
	if send(r.Model, "u"); r.msg != "nothing to undo" {
		t.Errorf("after one undo: %q", r.msg)
	}
}

func TestOpenKey(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.withFiles(t, testFile(1, "a.png"), testFile(2, ""))
	cmd := send(r.Model, "o", "a")
	r.wantRight(t, "opening 2 images…")
	if len(r.opened) != 0 {
		t.Error("opened in the update loop")
	}
	if send(r.Model, "o") != nil {
		t.Error("a second press opened them again")
	}
	r.wantRight(t, "already opening images")
	r.drain(cmd)
	if len(r.opened) != 1 || len(r.opened[0]) != 2 || r.opened[0][1].File.Number != 2 {
		t.Errorf("opened %+v, want both images once", r.opened)
	}
	send(r.Model, "k")
	if s := statusLine(r.Model); strings.Contains(s, "opening") {
		t.Errorf("bar = %q", s)
	}
	r.wantCalls(t)
}

func TestOpenKeyNamesMissingFiles(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	one, two, three := testFile(1, "a\u202e.png"), testFile(2, ""), testFile(3, "c.png")
	r.src.away = map[string]task.FileState{one.Hash: task.FileAway, two.Hash: task.FileCleaned}
	r.openErr = errors.New("tasker: found nothing to open an image with here")
	r.withFiles(t, one, two, three)
	cmd := send(r.Model, "o")
	const missing = "image 1 a.png: not on this machine; tasker sync gets it if the remote still has it · image 2: cleaned up 2026-12-31"
	r.wantRight(t, missing)
	if !r.msgWarn {
		t.Error("not shown as a warning")
	}
	r.drain(cmd)
	if len(r.opened) != 1 || len(r.opened[0]) != 1 || r.opened[0][0].File.Number != 3 {
		t.Errorf("opened %+v, want image 3", r.opened)
	}
	r.wantRight(t, "found nothing to open an image with here")

	r = newFileRig(t)
	r.src.away = map[string]task.FileState{two.Hash: task.FileCleaned}
	r.withFiles(t, two)
	if send(r.Model, "o") != nil {
		t.Error("the viewer was started for no image")
	}
	r.wantRight(t, "image 2: cleaned up 2026-12-31")
}

func TestOpenKeyWithoutFiles(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	cursorTo(t, r.Model, idAB1, "")
	if send(r.Model, "o") != nil {
		t.Error("the viewer was started for no image")
	}
	r.wantRight(t, "ab1/1ab1000 has no files")

	r.withFiles(t, testFile(1, "a.png"))
	r.src.err = errors.New("tasker: disk full")
	if send(r.Model, "o") != nil {
		t.Error("the viewer was started after an error")
	}
	r.wantRight(t, "disk full")
}

func TestPanelFiles(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	one, two := testFile(1, "a.png"), testFile(2, "b.png")
	r.src.away = map[string]task.FileState{two.Hash: task.FileAway}
	r.withFiles(t, one, two)
	send(r.Model, "tab")
	panel := func() string { return strings.Join(plainScreen(r.Model), "\n") }
	for _, want := range []string{"Files:", "1  a.png  30x20  2 KB", "2  b.png  not on this machine"} {
		if !strings.Contains(panel(), want) {
			t.Errorf("panel lacks %q:\n%s", want, panel())
		}
	}

	delete(r.src.away, two.Hash)
	refreshes, asks := r.src.refreshes, r.src.stateAsks
	r.finish(SyncResult{Text: "synced"})
	if s := panel(); !strings.Contains(s, "2  b.png  30x20") {
		t.Errorf("the panel is as before the sync:\n%s", s)
	}
	if r.src.refreshes != refreshes+1 || r.src.stateAsks == asks {
		t.Errorf("%d refreshes, %d asks after the sync", r.src.refreshes-refreshes, r.src.stateAsks-asks)
	}
}

// A long name does not push the date to a line of its own.
func TestPanelCutsFileNames(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.withFiles(t, testFile(1, strings.Repeat("long-", 20)+".png"))
	send(r.Model, "tab")
	_, width := r.layout()
	lines := r.detailText(width)
	i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "Files:") })
	if i < 0 || i != len(lines)-2 && lines[i+2] != "" {
		t.Fatalf("the file is not on one line:\n%s", strings.Join(lines, "\n"))
	}
	if l := lines[i+1]; !strings.Contains(l, "…  30x20") || ansi.StringWidth(l) != width {
		t.Errorf("%q is not the %d cells of the panel", l, width)
	}
}

// newCreateRig is a fileRig with a create row open for a subtask of ab1.
func newCreateRig(t *testing.T) *fileRig {
	t.Helper()
	r := newFileRig(t)
	r.src.boards = append(r.src.boards, board(t, append(standardSpecs(), newSpec(idAB1, ""))...))
	r.src.createdID = idNW1
	r.pasted = map[string][]string{onePath: {"a.png"}, twoPaths: {"a.png", "b.png"}}
	cursorTo(t, r.Model, idAB1, "")
	send(r.Model, "C")
	return r
}

const (
	onePath  = "/x/a.png "
	twoPaths = "/x/a.png /x/b.png"
	noFile   = "/x/readme"

	createdFix = `Create "Fix" parent="` + idAB1 + `" cat="" desc=""`
	attachedTo = "AttachFiles " + idNW1 + " "
)

func (r *fileRig) paste(text string) tea.Cmd {
	_, cmd := r.Update(tea.PasteMsg{Content: text})
	return cmd
}

func (r *fileRig) wantTitle(t *testing.T, want string) {
	t.Helper()
	if r.edit == nil || r.edit.line.String() != want {
		t.Errorf("edit = %+v, want the row open with %q", r.edit, want)
	}
}

// wantCreated checks that the row closed over a new task under the cursor.
func (r *fileRig) wantCreated(t *testing.T) {
	t.Helper()
	if r.mode != modeNormal || r.edit != nil || r.cursorLine().TaskID != idNW1 {
		t.Errorf("mode %v, cursor on %q, want the new task", r.mode, r.cursorLine().TaskID)
	}
}

func TestCreateWithFile(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	typeText(r.Model, "Fi")
	cmd := send(r.Model, "ctrl+v")
	r.wantRight(t, readingClipboard)
	r.drain(cmd)
	r.wantRight(t, "1 image, added on enter")
	r.drain(send(r.Model, "alt+v"))
	r.wantRight(t, "2 images, added on enter")
	send(r.Model, "x")
	r.wantRight(t, "2 images, added on enter")
	r.wantCalls(t)

	commands := r.src.commands
	send(r.Model, "enter")
	r.wantCalls(t, createdFix, attachedTo+"[1.png 2.png]")
	r.wantCreated(t)
	if r.src.commands != commands+1 || len(r.undos) != 1 {
		t.Errorf("%d commands and %d steps to undo, want 1 and 1", r.src.commands-commands, len(r.undos))
	}
	if got := r.src.summary.Message(); !strings.Contains(got, `new nw1/`) {
		t.Errorf("commit message %q", got)
	}
	if s := statusLine(r.Model); strings.Contains(s, "added on enter") {
		t.Errorf("bar = %q", s)
	}
}

func TestCreateDropsFilesOnEsc(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	r.drain(send(r.Model, "ctrl+v"))
	if send(r.Model, "p") != nil || r.reads != 1 {
		t.Error("p read the clipboard")
	}
	r.wantTitle(t, "p")
	late := send(r.Model, "ctrl+v")
	send(r.Model, "esc", "esc")
	if r.mode != modeNormal {
		t.Fatalf("mode = %v", r.mode)
	}
	if s := statusLine(r.Model); strings.Contains(s, "reading") {
		t.Errorf("bar = %q, for an image nobody waits for", s)
	}

	send(r.Model, "C") // a row of its own
	r.drain(late)
	typeText(r.Model, "Fix")
	send(r.Model, "enter")
	r.wantCalls(t, createdFix)
}

// The file is all there is to lose, and esc says so by dropping it.
func TestCreateEscWithOnlyAFile(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	r.drain(send(r.Model, "ctrl+v"))
	send(r.Model, "esc")
	if r.mode != modeNormal {
		t.Errorf("mode = %v", r.mode)
	}
}

func TestCreateWithoutATitleKeepsFiles(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	r.drain(send(r.Model, "ctrl+v"))
	send(r.Model, "enter")
	r.wantRight(t, emptyTitle)
	typeText(r.Model, "Fix")
	send(r.Model, "enter")
	r.wantCalls(t, createdFix, attachedTo+"[1.png]")
}

func TestCreateWaitsForTheClipboard(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	typeText(r.Model, "Fix")
	cmd := send(r.Model, "ctrl+v")
	send(r.Model, "ctrl+v", "enter", "j")
	r.wantCalls(t)
	r.wantTitle(t, "Fix")
	r.wantRight(t, readingClipboard)
	r.drain(cmd)
	r.wantCalls(t, createdFix, attachedTo+"[1.png 2.png]")
	r.wantCreated(t)

	r = newCreateRig(t)
	r.readErr = desktop.ErrNothing
	typeText(r.Model, "Fix")
	cmd = send(r.Model, "ctrl+v")
	send(r.Model, "enter")
	r.drain(cmd)
	r.wantCalls(t)
	r.wantTitle(t, "Fix")
	r.wantRight(t, "the clipboard holds no file and no image")
	send(r.Model, "enter")
	r.wantCalls(t, createdFix)

	// esc takes the enter back.
	r = newCreateRig(t)
	typeText(r.Model, "Fi")
	cmd = send(r.Model, "ctrl+v")
	send(r.Model, "enter", "esc", "x")
	r.drain(cmd)
	r.wantCalls(t)
	r.wantTitle(t, "Fix")
	r.wantRight(t, "1 image, added on enter")
}

// The parent can go while enter waits.
func TestCreateWaitingLosesItsParent(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	typeText(r.Model, "Fix")
	cmd := send(r.Model, "ctrl+v")
	send(r.Model, "enter")
	r.src.boards = []*task.Board{deletedElsewhere(t, idAB1, idAC3, idAD7, idAE2, idAF9)}
	r.Update(changedMsg{})
	r.drain(cmd)
	r.wantCalls(t)
	r.wantRight(t, createLeft)
	send(r.Model, "enter")
	if r.mode != modeNormal {
		t.Errorf("mode = %v", r.mode)
	}
}

func TestCreateAttachFails(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	r.src.writeErr, r.src.failAfter = errors.New("tasker: disk full"), 1
	r.drain(send(r.Model, "ctrl+v"))
	typeText(r.Model, "Fix")
	send(r.Model, "enter")
	r.wantCalls(t, createdFix, attachedTo+"[1.png]")
	r.wantCreated(t)
	r.wantRight(t, "disk full · 1 image not attached")
	if len(r.undos) != 1 {
		t.Errorf("%d steps to undo", len(r.undos))
	}

	// On the task, although something failed after that.
	r = newCreateRig(t)
	r.src.writeErr, r.src.failAfter = errReadBack, 1
	r.drain(send(r.Model, "ctrl+v"))
	r.drain(send(r.Model, "ctrl+v"))
	typeText(r.Model, "Fix")
	send(r.Model, "enter")
	r.wantCreated(t)
	r.wantRight(t, strings.TrimPrefix(errReadBack.Error(), "tasker: ")+" · images 1, 2 attached to nw1/8nw1000")

	// Nothing was made: the row keeps its files.
	r = newCreateRig(t)
	r.src.writeErr = errors.New("tasker: disk full")
	r.drain(send(r.Model, "ctrl+v"))
	typeText(r.Model, "Fix")
	send(r.Model, "enter")
	r.wantTitle(t, "Fix")
	r.wantRight(t, "disk full")
	send(r.Model, "enter")
	r.wantCalls(t, createdFix, createdFix, attachedTo+"[1.png]")
	r.wantCreated(t)

	// The task landed, but the board to attach on is not read.
	r = newCreateRig(t)
	r.src.writeErr, r.src.createdOnFail = errReadBack, &task.Task{ID: idNW1, Alias: "nw1", Title: "Fix"}
	r.drain(send(r.Model, "ctrl+v"))
	typeText(r.Model, "Fix")
	send(r.Model, "enter")
	r.wantCalls(t, createdFix)
	if s := r.right(); !strings.HasSuffix(s, " · 1 image not attached") {
		t.Errorf("bar = %q", s)
	}
}

func TestCreateInEditorKeepsFiles(t *testing.T) {
	t.Parallel()
	for _, waits := range []bool{false, true} {
		r := newCreateRig(t)
		f := &fakeEditor{saved: "# Fix\n"}
		r.opts.Editor, r.exec = []string{"ed"}, f.exec
		typeText(r.Model, "Draft")
		read := send(r.Model, "ctrl+v")
		var edit tea.Cmd
		if waits {
			if send(r.Model, "ctrl+e") != nil {
				t.Fatal("the editor opened over an image still being read")
			}
			_, edit = r.Update(read())
		} else {
			r.drain(read)
			edit = send(r.Model, "ctrl+e")
		}
		if r.mode != modeNormal {
			t.Errorf("mode = %v", r.mode)
		}
		r.drain(edit)
		r.wantCalls(t, createdFix, attachedTo+"[1.png]")
		r.wantCreated(t)
	}
}

// The row has closed by the time the editor returns, so files that did not get
// on a task are lost, and the bar says so.
func TestCreateInEditorLosesFiles(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name             string
		saved            string
		editErr, saveErr error
		want             string
	}{
		{"create fails", "# Fix\n", nil, errors.New("tasker: disk full"), "disk full"},
		{"empty title", "\n", nil, nil, createEmpty},
		{"editor fails", "# Fix\n", errors.New("exit status 1"), nil, "editor failed: exit status 1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for i, lost := range []string{"", " · 1 image not attached", " · 2 images not attached"} {
				r := newCreateRig(t)
				f := &fakeEditor{saved: c.saved, err: c.editErr}
				r.opts.Editor, r.exec = []string{"ed"}, f.exec
				r.src.writeErr = c.saveErr
				typeText(r.Model, "Draft")
				for range i {
					r.drain(send(r.Model, "ctrl+v"))
				}
				r.drain(send(r.Model, "ctrl+e"))
				r.wantRight(t, c.want+lost)
			}
		})
	}
}

// A message that has nothing to do with the files does not get them appended.
func TestLostFilesAreAMessageOfTheirOwn(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	f := &fakeEditor{saved: "\n"}
	r.opts.Editor, r.exec = []string{"ed"}, f.exec
	r.drain(send(r.Model, "ctrl+v"))
	edit := send(r.Model, "ctrl+e")
	r.setStatus("a repair failed", true)
	r.drain(edit)
	r.wantRight(t, "a repair failed")
	send(r.Model, "j")
	r.wantRight(t, "1 image not attached")
	if !r.warned() {
		t.Error("not shown as a warning")
	}
}

// The temporary file can be gone when the editor returns.
func TestCreateInEditorLosesItsFile(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	f := &fakeEditor{saved: "# Fix\n"}
	r.opts.Editor, r.exec = []string{"ed"}, f.exec
	r.drain(send(r.Model, "ctrl+v"))
	cmd := send(r.Model, "ctrl+e")
	if err := os.Remove(f.path); err != nil {
		t.Fatal(err)
	}
	r.drain(cmd)
	r.wantCalls(t)
	if s := r.msg; !strings.HasSuffix(s, " · 1 image not attached") {
		t.Errorf("bar = %q", s)
	}
}

func TestRenameRefusesFiles(t *testing.T) {
	t.Parallel()
	const refused = "finish the title first, then ctrl+v"
	for _, c := range []struct{ id, cat, title string }{
		{id: idAF9, title: "Revoke tokens"}, {cat: "legacy:tooling", title: "tooling"},
	} {
		r := newFileRig(t)
		r.pasted = map[string][]string{onePath: {"a.png"}}
		cursorTo(t, r.Model, c.id, c.cat)
		send(r.Model, "e")
		title := r.edit.line.String()
		for _, key := range []string{"ctrl+v", "alt+v"} {
			if send(r.Model, key) != nil {
				t.Errorf("%s read the clipboard", key)
			}
			r.wantRight(t, refused)
		}
		send(r.Model, "left")
		cmd := r.paste(onePath)
		send(r.Model, "enter") // which waits, and must not save
		r.drain(cmd)
		r.wantRight(t, refused)
		r.pasteErr = errors.New("tasker: a.png takes 60.0 MB")
		send(r.Model, "left")
		r.drain(r.paste(onePath))
		r.wantRight(t, refused)
		r.wantTitle(t, title)
		r.wantCalls(t)
	}
}

func TestPasteAttaches(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.pasted = map[string][]string{onePath: {"a.png"}, twoPaths: {"a.png", "b.png"}}
	cursorTo(t, r.Model, idAB1, "")
	r.setStatus("undid: something", false)
	bar := statusLine(r.Model)
	if r.paste("some text") != nil || len(r.checks) != 0 {
		t.Errorf("looked at %q, want nothing", r.checks)
	}
	if got := statusLine(r.Model); got != bar {
		t.Errorf("bar = %q, was %q", got, bar)
	}
	// A terminal on another machine pastes the path of a file that is there.
	r.drain(r.paste(noFile))
	r.wantRight(t, notHere)
	r.wantCalls(t)
	r.at = r.at.Add(resultStays)
	send(r.Model, "j", "k")

	cmd := r.paste(onePath)
	send(r.Model, "j")
	r.drain(cmd)
	r.wantCalls(t, "AttachFiles "+idAB1+" [a.png]")
	r.wantRight(t, "image 1 attached to ab1/1ab1000")
	r.at = r.at.Add(resultStays)
	send(r.Model, "k")

	r.setStatus("undid: something", false)
	r.drain(r.paste(twoPaths))
	r.wantCalls(t, "AttachFiles "+idAB1+" [a.png]", "AttachFiles "+idAB1+" [a.png b.png]")
	r.wantRight(t, "images 2, 3 attached to ab1/1ab1000")
	if len(r.undos) != 2 {
		t.Errorf("%d steps to undo, want one a paste", len(r.undos))
	}

	r.at = r.at.Add(resultStays)
	r.pasteErr = errors.New("tasker: a.png takes 60.0 MB")
	r.drain(r.paste(onePath))
	r.wantRight(t, "a.png takes 60.0 MB")
}

// slowPaste pastes text and returns its read and its tick, each to be run when
// the test says so.
func (r *fileRig) slowPaste(t *testing.T, text string) (read, tick tea.Cmd) {
	t.Helper()
	r.tick = func(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
		if d != pasteDelay {
			t.Errorf("tick after %v", d)
		}
		return func() tea.Msg { return fn(r.at) }
	}
	cmd := r.paste(text)
	if cmd == nil {
		t.Fatal("the paste started nothing")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("the paste started %T, want a read and a tick", batch)
	}
	return batch[0], batch[1]
}

func TestPasteOfNoFileHint(t *testing.T) {
	t.Parallel()
	rig := func(t *testing.T) *fileRig {
		r := newFileRig(t)
		r.pasted = map[string][]string{onePath: {"a.png"}}
		cursorTo(t, r.Model, idAB1, "")
		return r
	}
	const attached = "image 1 attached to ab1/1ab1000"

	r := rig(t)
	before := r.right()
	r.drain(r.paste("/x/a folder")) // looked at, and no path of a missing file
	r.wantRight(t, before)

	r = rig(t)
	r.setError(errors.New("disk full"))
	r.drain(r.paste(noFile))
	r.wantRight(t, notHere)

	r = rig(t)
	r.drain(r.paste(noFile))
	r.drain(r.paste(onePath))
	r.wantRight(t, notHere+msgSep+attached)
	r = rig(t)
	r.drain(r.paste(onePath))
	r.drain(r.paste(noFile))
	r.wantRight(t, attached+msgSep+notHere)
	r.drain(r.paste(noFile))
	r.wantRight(t, attached+msgSep+notHere)

	// A prompt opened meanwhile stays in view, and the hint waits for its end.
	r = rig(t)
	cmd := r.paste(noFile)
	send(r.Model, "/", "a")
	bar := statusLine(r.Model)
	r.drain(cmd)
	if got := statusLine(r.Model); got != bar {
		t.Errorf("bar = %q, was %q", got, bar)
	}
	send(r.Model, "esc")
	r.wantRight(t, notHere)
}

func TestSlowPasteShows(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		rig  func(t *testing.T) *fileRig
		done string
		text string // the bar after a paste of no file, "" for what it was
	}{
		{"on a task", func(t *testing.T) *fileRig {
			r := newFileRig(t)
			r.pasted = map[string][]string{onePath: {"a.png"}}
			cursorTo(t, r.Model, idAB1, "")
			return r
		}, "image 1 attached to ab1/1ab1000", notHere},
		// The message there is cannot hide it, as no key was pressed.
		{"under a message", func(t *testing.T) *fileRig {
			r := newFileRig(t)
			r.pasted = map[string][]string{onePath: {"a.png"}}
			cursorTo(t, r.Model, idAB1, "")
			r.setStatus("undid: something", false)
			return r
		}, "image 1 attached to ab1/1ab1000", notHere},
		{"on a new task", newCreateRig, "1 image, added on enter", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := c.rig(t)
			before := r.right()
			after := before
			if c.text != "" {
				after = c.text
			}
			read, tick := r.slowPaste(t, onePath)
			r.wantRight(t, before)
			r.at = r.at.Add(pasteDelay - 1)
			r.wantRight(t, before)
			r.at = r.at.Add(1)
			r.drain(tick)
			r.wantRight(t, readingPaste)
			r.drain(read)
			r.wantRight(t, c.done)

			// So it is with no file, whenever its tick comes.
			r = c.rig(t)
			read, tick = r.slowPaste(t, noFile)
			r.at = r.at.Add(pasteDelay)
			r.drain(tick)
			r.wantRight(t, readingPaste)
			r.drain(read)
			r.wantRight(t, after)

			r = c.rig(t)
			read, tick = r.slowPaste(t, noFile)
			r.drain(read)
			r.at = r.at.Add(pasteDelay)
			r.drain(tick)
			r.wantRight(t, after)
		})
	}
}

// A message newer than the paste is not hidden, nor is one shown for a row that
// has closed.
func TestSlowPasteGivesWay(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	cursorTo(t, r.Model, idAB1, "")
	r.setStatus("undid: something", false)
	r.slowPaste(t, onePath)
	r.setStatus("undid: more", false)
	r.at = r.at.Add(pasteDelay)
	r.wantRight(t, "undid: more")

	r = newCreateRig(t)
	r.slowPaste(t, onePath)
	send(r.Model, "esc", "esc")
	r.at = r.at.Add(pasteDelay)
	if s := statusLine(r.Model); strings.Contains(s, "reading") {
		t.Errorf("bar = %q", s)
	}
}

func TestPasteElsewhereIsIgnored(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	cursorTo(t, r.Model, "", "legacy:tooling")
	if r.paste(onePath) != nil {
		t.Error("looked at a paste on a header")
	}
	cursorTo(t, r.Model, idAB1, "")
	send(r.Model, "?")
	if r.paste(onePath) != nil {
		t.Error("looked at a paste in the key window")
	}
	send(r.Model, "esc")
	r.opts.ReadPasted = nil
	if r.paste(onePath) != nil {
		t.Error("switched off, a paste acted")
	}
}

// Two pastes keep their order, and so their numbers.
func TestPastesRunInTurn(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.pasted = map[string][]string{onePath: {"a.png"}, twoPaths: {"b.png", "c.png"}}
	cursorTo(t, r.Model, idAB1, "")
	first := r.paste(onePath)
	if r.paste(twoPaths) != nil {
		t.Error("the second paste is read beside the first")
	}
	r.drain(first)
	r.wantCalls(t, "AttachFiles "+idAB1+" [a.png]", "AttachFiles "+idAB1+" [b.png c.png]")
}

func TestPasteWhileTyping(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	typeText(r.Model, "F")
	cmd := r.paste(onePath)
	typeText(r.Model, "ix")
	r.wantTitle(t, "Fix") // typing goes on before the paste is looked at
	r.drain(cmd)
	r.wantTitle(t, "Fix")
	r.wantRight(t, "1 image, added on enter")
	r.drain(r.paste(twoPaths))
	r.wantRight(t, "3 images, added on enter")
	send(r.Model, "enter")
	r.wantCalls(t, createdFix, attachedTo+"[a.png a.png b.png]")
	r.wantCreated(t)

	// Text goes in where the cursor was, before the keys pressed after it.
	r = newCreateRig(t)
	typeText(r.Model, "ab")
	send(r.Model, "left")
	cmd = r.paste(noFile)
	send(r.Model, "backspace", "1")
	r.paste("2")
	if r.paste("/y") != nil {
		t.Error("the second path is looked at beside the first")
	}
	send(r.Model, "3", "end", "4")
	r.drain(cmd)
	r.wantTitle(t, "a/x/readm12/y3b4")

	// Plain text goes in at once.
	r = newCreateRig(t)
	if r.paste("Fix") != nil {
		t.Error("looked at plain text")
	}
	r.wantTitle(t, "Fix")

	// Without a reader every paste is text.
	r.opts.ReadPasted = nil
	r.paste(noFile)
	r.wantTitle(t, "Fix"+noFile)
}

func TestEnterWaitsForAPaste(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	typeText(r.Model, "Fix")
	cmd := r.paste(onePath)
	send(r.Model, "enter")
	r.wantCalls(t)
	r.wantRight(t, readingPaste)
	r.drain(cmd)
	r.wantCalls(t, createdFix, attachedTo+"[a.png]")
	r.wantCreated(t)

	r = newCreateRig(t)
	cmd = r.paste(noFile)
	send(r.Model, "enter")
	r.drain(cmd)
	r.wantCalls(t, `Create "`+noFile+`" parent="`+idAB1+`" cat="" desc=""`)

	r = newCreateRig(t)
	r.pasteErr = errors.New("tasker: a\u202e.png takes 60.0 MB")
	typeText(r.Model, "Fix")
	cmd = r.paste(onePath)
	send(r.Model, "enter")
	r.drain(cmd)
	r.wantCalls(t)
	r.wantTitle(t, "Fix")
	r.wantRight(t, "a.png takes 60.0 MB")
}

// A paste that is still looked at may be text, which esc must not lose.
func TestEscOverAPasteArmsTheDiscard(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	cmd := r.paste(noFile)
	send(r.Model, "esc")
	r.drain(cmd)
	r.wantTitle(t, noFile)
	r.wantRight(t, discardHint)
}

func TestHoldFiles(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	r.clip = []attachment.Prepared{prepared("crash.log"), prepared("a.png")}
	typeText(r.Model, "Fix")
	r.drain(send(r.Model, "ctrl+v"))
	r.wantRight(t, "2 files, added on enter")

	send(r.Model, "enter")
	r.wantCalls(t, createdFix, attachedTo+"[crash.log a.png]")
	r.wantCreated(t)

	r = newCreateRig(t)
	r.clip = []attachment.Prepared{prepared("a.png")}
	typeText(r.Model, "Fix")
	r.drain(send(r.Model, "ctrl+v"))
	r.wantRight(t, "1 image, added on enter")
	r.clip = []attachment.Prepared{prepared("b.png"), prepared("c.png")}
	r.drain(send(r.Model, "ctrl+v"))
	r.wantRight(t, "3 images, added on enter")
}

func TestAttachText(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	r.readErr = desktop.ErrText
	typeText(r.Model, "Fix")
	r.drain(send(r.Model, "ctrl+v"))
	r.wantRight(t, "the clipboard holds text, not a file or an image")
	r.wantTitle(t, "Fix")
	r.wantCalls(t)
	send(r.Model, "enter")
	r.wantCalls(t, createdFix)
	r.wantCreated(t)
}

func TestPasteFileInTitle(t *testing.T) {
	t.Parallel()
	r := newCreateRig(t)
	r.pasted["/tmp/crash.log"] = []string{"crash.log"}
	r.drain(r.paste("/tmp/crash.log"))
	r.wantRight(t, "1 file, added on enter")
	r.wantTitle(t, "")
	r.drain(r.paste("see /tmp/crash.log"))
	r.wantTitle(t, "see /tmp/crash.log")
	r.wantRight(t, "1 file, added on enter")
	typeText(r.Model, "!")
	send(r.Model, "enter")
	r.wantCalls(t, `Create "see /tmp/crash.log!" parent="`+idAB1+`" cat="" desc=""`, attachedTo+"[crash.log]")
}

func TestAttachNamesTheKind(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.clip = []attachment.Prepared{prepared("crash.log")}
	cursorTo(t, r.Model, idAB1, "")
	r.drain(send(r.Model, "p"))
	r.wantRight(t, "file 1 attached to ab1/1ab1000")

	r = newFileRig(t)
	r.clip = []attachment.Prepared{prepared("crash.log"), prepared("a.png")}
	cursorTo(t, r.Model, idCJ5, "")
	cmd := send(r.Model, "p")
	var left []taskSpec
	for _, s := range standardSpecs() {
		if s.id != idCJ5 {
			left = append(left, s)
		}
	}
	r.src.boards = []*task.Board{board(t, left...)}
	r.Update(changedMsg{})
	r.drain(cmd)
	r.wantRight(t, "files not attached: cj5/6cj5000 left the board")

	if got := notAttached([]attachment.Prepared{prepared("a.png"), prepared("b.log")}); got != "2 files not attached" {
		t.Errorf("notAttached = %q", got)
	}
	if got := notAttached([]attachment.Prepared{prepared("a.png")}); got != "1 image not attached" {
		t.Errorf("notAttached = %q", got)
	}
}

func TestOpenWithOtherFiles(t *testing.T) {
	t.Parallel()
	image, log, cleaned := testFile(1, "a.png"), otherFile(2, "crash.log"), otherFile(3, "old.log")
	r := newFileRig(t)
	r.src.away = map[string]task.FileState{cleaned.Hash: task.FileCleaned}
	r.withFiles(t, image, log, cleaned)
	ref := adRef(r)
	cmd := send(r.Model, "o")
	r.wantRight(t, "1 other file not opened; tasker files "+ref+" --save")
	r.drain(cmd)
	if len(r.opened) != 1 || len(r.opened[0]) != 1 || r.opened[0][0].File.Number != 1 {
		t.Errorf("opened %+v, want the image alone", r.opened)
	}
	r.wantRight(t, "1 other file not opened; tasker files "+ref+" --save")

	// Without images nothing is opened.
	r = newFileRig(t)
	r.src.away = map[string]task.FileState{cleaned.Hash: task.FileCleaned}
	r.withFiles(t, log, cleaned)
	ref = adRef(r)
	if send(r.Model, "o") != nil {
		t.Error("the viewer was started for no image")
	}
	r.wantRight(t, "1 other file not opened; tasker files "+ref+" --save")
	if !r.msgWarn {
		t.Error("not shown as a warning")
	}

	// Plural, and what is not here named after the count: there is no use in
	// --save for it.
	log2 := otherFile(4, "b.log")
	away := testFile(5, "gone.png")
	r = newFileRig(t)
	r.src.away = map[string]task.FileState{away.Hash: task.FileAway}
	r.withFiles(t, log, log2, away)
	ref = adRef(r)
	send(r.Model, "o")
	r.wantRight(t, "2 other files not opened; tasker files "+ref+" --save · image 5 gone.png: "+
		render.MissingReason(task.MissingFile{State: task.FileAway}))

	gone, huge := otherFile(6, "gone.log"), otherFile(7, "huge.log")
	r = newFileRig(t)
	r.src.away = map[string]task.FileState{gone.Hash: task.FileAway, huge.Hash: task.FileTooLarge}
	r.withFiles(t, image, gone, huge)
	cmd = send(r.Model, "o")
	said := "file 6 gone.log: " + render.MissingReason(task.MissingFile{State: task.FileAway}) +
		" · file 7 huge.log: " + render.MissingReason(task.MissingFile{State: task.FileTooLarge})
	r.wantRight(t, said)
	r.drain(cmd)
	if len(r.opened) != 1 {
		t.Errorf("opened %+v, want the image", r.opened)
	}

	// The names of the others stay out, and a cleaned one is not mentioned.
	r = newFileRig(t)
	r.src.away = map[string]task.FileState{log.Hash: task.FileCleaned}
	r.withFiles(t, log)
	ref = adRef(r)
	send(r.Model, "o")
	r.wantRight(t, ref+" has no images to open")

	// A viewer that fails is reported at once, over the count.
	r = newFileRig(t)
	r.openErr = errors.New("tasker: no viewer")
	r.withFiles(t, image, log)
	r.drain(send(r.Model, "o"))
	r.wantRight(t, "no viewer")

	// A message from a later key stays, and the error follows it.
	r = newFileRig(t)
	r.openErr = errors.New("tasker: no viewer")
	r.withFiles(t, image, log)
	cmd = send(r.Model, "o")
	r.setStatus("newer", true)
	r.drain(cmd)
	r.wantRight(t, "newer")
	send(r.Model, "k")
	r.wantRight(t, "no viewer")
}

func TestOpenOtherFilesFitTheBar(t *testing.T) {
	t.Parallel()
	log := otherFile(2, "crash.log")
	away := testFile(5, strings.Repeat("long ", 40)+".png")
	r := newFileRig(t)
	r.src.away = map[string]task.FileState{away.Hash: task.FileAway}
	r.withFiles(t, log, away)
	ref := adRef(r)
	sized(r.Model, 200, 12)
	send(r.Model, "o")
	got := r.msg
	prefix := "1 other file not opened; tasker files " + ref + " --save · image 5 "
	if !strings.HasPrefix(got, prefix) || ansi.StringWidth(got) > 200 {
		t.Errorf("bar = %q (%d wide)", got, ansi.StringWidth(got))
	}

	// At 80 columns the bar is one line within the window, with the count whole.
	r = newFileRig(t)
	r.src.away = map[string]task.FileState{away.Hash: task.FileAway}
	r.withFiles(t, log, away)
	sized(r.Model, 80, 12)
	send(r.Model, "o")
	bar := statusLine(r.Model)
	count := "1 other file not opened; tasker files " + ref + " --save"
	if ansi.StringWidth(bar) > 80 || !strings.Contains(bar, count) {
		t.Errorf("bar = %q (%d wide), want the count whole in 80", bar, ansi.StringWidth(bar))
	}
	if n := len(plainScreen(r.Model)); n != 12 {
		t.Errorf("%d lines, want 12", n)
	}
}

// otherFile is a file that is no image.
func otherFile(number int, name string) task.File {
	f := testFile(number, name)
	f.Format, f.Width, f.Height = "", 0, 0
	return f
}

// adRef is how the bar names the task ad7.
func adRef(r *fileRig) string { return render.HeaderRef(r.src.Board().Tasks[idAD7]) }

const (
	stillClipboard = "still reading the clipboard; again to quit without it"
	stillPaste     = "still reading the pasted files; again to quit without them"
)

func TestQuitWaitsForTheFiles(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]struct {
		keys []string // that lead to the mode the quit is pressed in
		quit string
	}{
		"q":          {nil, "q"},
		"ctrl+c":     {nil, "ctrl+c"},
		"key window": {[]string{"?"}, "ctrl+c"},
		"move":       {[]string{"m"}, "q"},
		"question":   {[]string{"D"}, "ctrl+c"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newFileRig(t)
			cursorTo(t, r.Model, idAB1, "")
			send(r.Model, "p")
			send(r.Model, start.keys...)
			mode := r.mode
			if send(r.Model, start.quit); r.quitting {
				t.Fatal("the first press quit")
			}
			if s := statusLine(r.Model); !strings.Contains(s, stillClipboard) {
				t.Errorf("bar = %q", s)
			}
			if r.mode != mode {
				t.Errorf("mode = %v, want %v still", r.mode, mode)
			}
			if send(r.Model, start.quit); !r.quitting {
				t.Error("the second press did not quit")
			}
		})
	}
}

func TestQuitWaitsForAPaste(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.pasted = map[string][]string{onePath: {"a.png"}}
	cursorTo(t, r.Model, idAB1, "")
	r.paste(onePath)
	send(r.Model, "q")
	if r.quitting {
		t.Fatal("the first press quit")
	}
	r.wantRight(t, stillPaste)
}

func TestQuitAsksAgain(t *testing.T) {
	t.Parallel()
	// Another key takes the first press back.
	r := newFileRig(t)
	cursorTo(t, r.Model, idAB1, "")
	cmd := send(r.Model, "p")
	send(r.Model, "q", "j", "q")
	if r.quitting {
		t.Error("quit on a press of its own")
	}
	// Once the files are on the task, one press is enough, and the bar
	// no longer says that they are read.
	r.drain(cmd)
	r.wantRight(t, "image 1 attached to ab1/1ab1000")
	if send(r.Model, "q"); !r.quitting {
		t.Error("did not quit with nothing left to read")
	}

	// So does a file asked for after it.
	r = newFileRig(t)
	r.pasted = map[string][]string{onePath: {"a.png"}}
	cursorTo(t, r.Model, idAB1, "")
	cmd = send(r.Model, "p")
	send(r.Model, "q")
	r.drain(cmd)
	r.paste(onePath)
	if send(r.Model, "q"); r.quitting {
		t.Error("quit without the paste, which was not asked about")
	}

	// A row that closed waits for nothing.
	r = newCreateRig(t)
	send(r.Model, "ctrl+v", "esc", "esc")
	if send(r.Model, "q"); !r.quitting {
		t.Errorf("did not quit in mode %v", r.mode)
	}
}

func TestOpenHint(t *testing.T) {
	t.Parallel()
	image, log := testFile(1, "a.png"), otherFile(2, "a.log")
	bar := func(change func(*fileRig), files ...task.File) string {
		r := newFileRig(t)
		r.withFiles(t, files...)
		if change != nil {
			change(r)
		}
		return statusLine(r.Model)
	}
	const hint = "enter edit  o open  "
	if s := bar(nil, log, image); !strings.Contains(s, hint) {
		t.Errorf("an image: bar = %q", s)
	}
	for name, s := range map[string]string{
		"no files":    bar(nil),
		"no image":    bar(nil, log),
		"on a header": bar(func(r *fileRig) { cursorTo(t, r.Model, "", "legacy:backend") }, image),
		"marks":       bar(func(r *fileRig) { send(r.Model, "space") }, image),
		"cleaned up": bar(func(r *fileRig) {
			r.src.Board().Tasks[idAD7].Cleaned = []task.CleanedMark{{Hash: image.Hash, Added: image.Added, When: time.Unix(9, 0)}}
		}, image),
	} {
		if strings.Contains(s, "o open") {
			t.Errorf("%s: bar = %q", name, s)
		}
	}
}

// wantOpened checks the numbers of the images opened, one list a press.
func (r *fileRig) wantOpened(t *testing.T, want ...[]int) {
	t.Helper()
	var got [][]int
	for _, files := range r.opened {
		var numbers []int
		for _, f := range files {
			numbers = append(numbers, f.File.Number)
		}
		got = append(got, numbers)
	}
	if !slices.EqualFunc(got, want, slices.Equal[[]int]) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

// Of several images the window opens the one under its cursor, which starts on
// the newest, or all.
func TestPickImage(t *testing.T) {
	t.Parallel()
	one, two, three := testFile(1, "a.png"), testFile(2, "b.png"), testFile(3, "c.png")
	two.Added = two.Added.Add(time.Hour)
	for name, c := range map[string]struct {
		keys []string
		want []int
	}{
		"enter":      {[]string{"enter"}, []int{2}},
		"o":          {[]string{"o"}, []int{2}},
		"up":         {[]string{"up", "enter"}, []int{1}},
		"past top":   {[]string{"k", "k", "k", "enter"}, []int{1}},
		"down":       {[]string{"j", "enter"}, []int{3}},
		"past end":   {[]string{"down", "down", "enter"}, []int{3}},
		"first":      {[]string{"g", "enter"}, []int{1}},
		"last":       {[]string{"G", "enter"}, []int{3}},
		"all":        {[]string{"a"}, []int{1, 2, 3}},
		"other keys": {[]string{"d", "x", "space", "?", "enter"}, []int{2}},
	} {
		r := newFileRig(t)
		r.withFiles(t, one, two, otherFile(4, "x.log"), three)
		if send(r.Model, "o"); r.mode != modeOpen || len(r.opened) > 0 {
			t.Fatalf("%s: mode %v, opened %v", name, r.mode, r.opened)
		}
		r.wantRight(t, "1 other file not opened; tasker files "+adRef(r)+" --save")
		t.Log(name)
		r.drain(send(r.Model, c.keys...))
		r.wantOpened(t, c.want)
		if r.mode != modeNormal {
			t.Errorf("%s: mode %v after it", name, r.mode)
		}
		r.wantCalls(t)
	}
}

// The window has its keys in its bottom line, so the bar leaves them to the
// message; only where the window has no room for that line are they in the bar.
func TestPickKeysAreShownOnce(t *testing.T) {
	t.Parallel()
	for height, inBar := range map[int]bool{14: false, 5: false, 4: true} {
		r := newFileRig(t)
		r.withFiles(t, testFile(1, "a.png"), testFile(2, "b.png"), otherFile(3, "x.log"))
		sized(r.Model, 80, height)
		if send(r.Model, "o"); r.mode != modeOpen {
			t.Fatalf("height %d: mode %v", height, r.mode)
		}
		if bar := statusLine(r.Model); strings.Contains(bar, "enter open") != inBar ||
			!strings.Contains(bar, "1 other file not opened") {
			t.Errorf("height %d: bar = %q, keys in it: want %v", height, bar, inBar)
		}
		tree := strings.Join(r.pickLines(80, r.treeHeight()), "\n")
		if strings.Contains(ansi.Strip(tree), "enter open") == inBar {
			t.Errorf("height %d: window = %q, keys in it: want %v", height, tree, !inBar)
		}
	}
}

// Files attached together have one time: the last of them counts as the newest.
func TestPickStartsOnTheLastOfOneTime(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.withFiles(t, testFile(1, ""), testFile(2, ""))
	r.drain(send(r.Model, "o", "enter"))
	r.wantOpened(t, []int{2})
}

func TestPickCloses(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"esc", "q"} {
		r := newFileRig(t)
		r.withFiles(t, testFile(1, ""), testFile(2, ""))
		if send(r.Model, "o", k) != nil || r.mode != modeNormal || r.quitting {
			t.Errorf("%s: mode %v, quitting %v", k, r.mode, r.quitting)
		}
	}
	r := newFileRig(t)
	r.withFiles(t, testFile(1, ""), testFile(2, ""))
	if send(r.Model, "o", "ctrl+c"); !r.quitting {
		t.Error("ctrl+c does not quit")
	}
}

func TestPickWheel(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.withFiles(t, testFile(1, ""), testFile(2, ""))
	send(r.Model, "o")
	r.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	r.drain(send(r.Model, "enter"))
	r.wantOpened(t, []int{1})
}

func TestPickWindow(t *testing.T) {
	t.Parallel()
	r := newFileRig(t)
	r.withFiles(t, testFile(1, "a.png"), testFile(2, "b.png"))
	send(r.Model, "o")
	r.Model.opts.Color = false
	screen := strings.Join(plainScreen(r.Model), "\n")
	for _, want := range []string{"─ open an image of " + adRef(r) + " ", "1  a.png  30x20  2 KB  ", "2  b.png  30x20  2 KB  ", "enter open  a all  esc close"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen lacks %q:\n%s", want, screen)
		}
	}
	for _, line := range strings.Split(r.screen(), "\n") {
		if strings.Contains(line, "b.png") && !strings.Contains(line[:strings.Index(line, "b.png")], reverseOn) {
			t.Errorf("the cursor does not show: %q", line)
		}
	}
}

// Whatever the size, the window stays in the tree's place and shows the image
// under the cursor, and a long name gives way to the date.
func TestPickWindowFits(t *testing.T) {
	t.Parallel()
	var files []task.File
	for i := 1; i <= 9; i++ {
		files = append(files, testFile(i, fmt.Sprintf("%d-%s.png", i, strings.Repeat("long", 30))))
	}
	for w := 1; w <= 130; w += 3 {
		for h := 1; h <= 14; h++ {
			r := newFileRig(t)
			r.withFiles(t, files...)
			sized(r.Model, w, h)
			send(r.Model, "o", "g", "j", "j", "j")
			rows := plainScreen(r.Model)
			if len(rows) != h {
				t.Fatalf("%dx%d: %d rows", w, h, len(rows))
			}
			for _, row := range rows {
				if ansi.StringWidth(row) > w {
					t.Fatalf("%dx%d: %q is too wide", w, h, row)
				}
			}
			all := strings.Join(rows[:h-1], "\n")
			if w >= 20 && h >= 2 && !strings.Contains(all, "4  4") {
				t.Fatalf("%dx%d: the cursor's image is not shown:\n%s", w, h, all)
			}
			if date := files[3].Added.Local().Format("2006-01-02 15:04"); w >= 60 && h >= 2 && !strings.Contains(all, date) {
				t.Fatalf("%dx%d: no date:\n%s", w, h, all)
			}
		}
	}
}
