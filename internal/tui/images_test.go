package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/task"
)

// imageRig is a model with a clipboard and a viewer of the test's.
type imageRig struct {
	*syncRig
	reads   int
	readErr error
	opened  [][]task.ImageFile
	openErr error
}

// newImageRig is a rig whose n-th read of the clipboard gives the image <n>.png.
func newImageRig(t *testing.T) *imageRig {
	t.Helper()
	r := &imageRig{syncRig: newSyncRig(t)}
	sized(r.Model, 240, 24)
	r.opts.ReadClipboard = func() (picture.Prepared, error) {
		r.reads++
		return picture.Prepared{Name: fmt.Sprintf("%d.png", r.reads)}, r.readErr
	}
	r.opts.OpenImages = func(files []task.ImageFile) error {
		r.opened = append(r.opened, files)
		return r.openErr
	}
	return r
}

// withImages puts images on the task ad7 and the cursor on it.
func (r *imageRig) withImages(t *testing.T, images ...task.Image) {
	t.Helper()
	specs := standardSpecs()
	for _, im := range images {
		specs[2].labels = append(specs[2].labels, im.Label())
	}
	r.src.boards = []*task.Board{board(t, specs...)}
	r.rebuild()
	cursorTo(t, r.Model, idAD7, "")
}

func testImage(number int, name string) task.Image {
	return task.Image{Number: number, Hash: strings.Repeat(fmt.Sprint(number), 40), Width: 30, Height: 20,
		Bytes: 2048, Added: time.Unix(5, 0), Name: name}
}

func (r *imageRig) wantCalls(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(r.src.calls, want) {
		t.Errorf("calls = %q, want %q", r.src.calls, want)
	}
	if len(r.src.outside) > 0 {
		t.Errorf("written outside a command: %q", r.src.outside)
	}
}

// warned reports whether the bar's result is a warning.
func (r *imageRig) warned() bool { return r.sync.result != nil && r.sync.result.Warn }

const readingClipboard = "reading the clipboard…"

func TestAttachKey(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"ctrl+v", "alt+v", "p"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			r := newImageRig(t)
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
			r.wantCalls(t, "AttachImages "+idAB1+" [1.png]")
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
	r := newImageRig(t)
	cursorTo(t, r.Model, idAB1, "")
	cmd := send(r.Model, "p")
	send(r.Model, "j")
	r.wantRight(t, readingClipboard)
	r.drain(cmd)
	r.wantCalls(t, "AttachImages "+idAB1+" [1.png]")
	if got := r.cursorLine().TaskID; got == idAB1 {
		t.Error("the attach moved the cursor back")
	}
}

func TestAttachTaskGone(t *testing.T) {
	t.Parallel()
	r := newImageRig(t)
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
	r := newImageRig(t)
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
	r.wantCalls(t, "AttachImages "+idAB1+" [1.png]", "AttachImages "+idAB1+" [2.png]")
	r.wantRight(t, "image 1 attached to ab1/1ab1000 · image 2 attached to ab1/1ab1000")
}

func TestAttachErrors(t *testing.T) {
	t.Parallel()
	for _, err := range []error{desktop.ErrNoImage, &desktop.NoClipboardError{Hint: "install xclip"}} {
		r := newImageRig(t)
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

func TestImageKeysRefuse(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"p", "o"} {
		r := newImageRig(t)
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

// An image can be on the task although something failed after that.
func TestAttachedWithAnError(t *testing.T) {
	t.Parallel()
	r := newImageRig(t)
	r.src.writeErr = fmt.Errorf("%w: disk full", task.ErrReadBack)
	cursorTo(t, r.Model, idAB1, "")
	r.drain(send(r.Model, "p"))
	said := strings.TrimPrefix(r.src.writeErr.Error(), "tasker: ")
	r.wantRight(t, "image 1 attached to ab1/1ab1000 · "+said)
	if !r.warned() || len(r.undos) != 1 {
		t.Errorf("warn %v, %d steps to undo", r.warned(), len(r.undos))
	}

	r = newImageRig(t)
	r.src.writeErr = errors.New("tasker: disk full")
	cursorTo(t, r.Model, idAB1, "")
	r.drain(send(r.Model, "p"))
	r.wantRight(t, "disk full")

	r = newImageRig(t)
	r.src.commandWarning = "a repair failed"
	cursorTo(t, r.Model, idAB1, "")
	r.drain(send(r.Model, "p"))
	r.wantRight(t, "image 1 attached to ab1/1ab1000 · a repair failed")
}

// What became of an image does not cover what the user is typing or answering.
func TestAttachResultWaits(t *testing.T) {
	t.Parallel()
	r := newImageRig(t)
	cursorTo(t, r.Model, idAB1, "")
	cmd := send(r.Model, "p")
	send(r.Model, "L")
	if r.mode != modePrompt {
		t.Fatal("no prompt")
	}
	r.drain(cmd)
	r.wantCalls(t, "AttachImages "+idAB1+" [1.png]")
	r.wantNoResult(t, "attached")
	r.at = r.at.Add(time.Minute)
	send(r.Model, "esc")
	r.wantRight(t, "image 1 attached to ab1/1ab1000")
}

// A sync that ends right after an image failed does not hide that, and the
// other way round.
func TestImageAndSyncResultsBothShow(t *testing.T) {
	t.Parallel()
	r := newImageRig(t)
	r.readErr = desktop.ErrNoImage
	cursorTo(t, r.Model, idAB1, "")
	send(r.Model, "f5")
	r.drain(send(r.Model, "p"))
	r.finish(SyncResult{Text: "synced"})
	r.wantRight(t, "the clipboard holds no image · synced")
	if !r.warned() {
		t.Error("the warning became a notice")
	}
	r.at = r.at.Add(resultStays)
	r.drain(send(r.Model, "p"))
	r.wantRight(t, "the clipboard holds no image")
}

func TestAttachUndo(t *testing.T) {
	t.Parallel()
	r := newImageRig(t)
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
	r := newImageRig(t)
	r.withImages(t, testImage(1, "a.png"), testImage(2, ""))
	cmd := send(r.Model, "o")
	r.wantRight(t, "opening 2 images…")
	if len(r.opened) != 0 {
		t.Error("opened in the update loop")
	}
	if send(r.Model, "o") != nil {
		t.Error("a second press opened them again")
	}
	r.wantRight(t, "already opening images")
	r.drain(cmd)
	if len(r.opened) != 1 || len(r.opened[0]) != 2 || r.opened[0][1].Image.Number != 2 {
		t.Errorf("opened %+v, want both images once", r.opened)
	}
	send(r.Model, "k")
	if s := statusLine(r.Model); strings.Contains(s, "opening") {
		t.Errorf("bar = %q", s)
	}
	r.wantCalls(t)
}

func TestOpenKeyNamesMissingImages(t *testing.T) {
	t.Parallel()
	r := newImageRig(t)
	one, two, three := testImage(1, "a\u202e.png"), testImage(2, ""), testImage(3, "c.png")
	r.src.away = map[string]task.ImageState{one.Hash: task.ImageAway, two.Hash: task.ImageRemoved}
	r.openErr = errors.New("tasker: found nothing to open an image with here")
	r.withImages(t, one, two, three)
	r.drain(send(r.Model, "o"))
	const missing = "image 1 a.png: not on this machine; tasker sync gets it if the remote still has it · image 2: removed"
	r.wantRight(t, missing)
	if !r.msgWarn {
		t.Error("not shown as a warning")
	}
	if len(r.opened) != 1 || len(r.opened[0]) != 1 || r.opened[0][0].Image.Number != 3 {
		t.Errorf("opened %+v, want image 3", r.opened)
	}
	send(r.Model, "k")
	r.wantRight(t, "found nothing to open an image with here")

	r = newImageRig(t)
	r.src.away = map[string]task.ImageState{two.Hash: task.ImageRemoved}
	r.withImages(t, two)
	if send(r.Model, "o") != nil {
		t.Error("the viewer was started for no image")
	}
	r.wantRight(t, "image 2: removed")
}

func TestOpenKeyWithoutFiles(t *testing.T) {
	t.Parallel()
	r := newImageRig(t)
	cursorTo(t, r.Model, idAB1, "")
	if send(r.Model, "o") != nil {
		t.Error("the viewer was started for no image")
	}
	r.wantRight(t, "ab1/1ab1000 has no images")

	r.withImages(t, testImage(1, "a.png"))
	r.src.err = errors.New("tasker: disk full")
	if send(r.Model, "o") != nil {
		t.Error("the viewer was started after an error")
	}
	r.wantRight(t, "disk full")
}

func TestPanelImages(t *testing.T) {
	t.Parallel()
	r := newImageRig(t)
	one, two := testImage(1, "a.png"), testImage(2, "b.png")
	r.src.away = map[string]task.ImageState{two.Hash: task.ImageAway}
	r.withImages(t, one, two)
	send(r.Model, "tab")
	panel := func() string { return strings.Join(plainScreen(r.Model), "\n") }
	for _, want := range []string{"Images:", "1  a.png  30x20  2 KB", "2  b.png  not on this machine"} {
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
