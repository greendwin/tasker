// This file is the images of a task: p attaches the one in the clipboard, a
// paste of paths those files, o opens them. On the row of a new task they are
// held until it is made. Reading and opening take seconds under WSL, so both run
// in the background; the source is only asked in the update loop.
package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// imageWork is what runs in the background for images.
type imageWork struct {
	// clipboard and pastes are what was asked for and is not read yet, in
	// order. One read of each runs at a time, for the first; a slow clipboard
	// does not hold up a paste, which may be text.
	clipboard, pastes []imageRead
	// opening is how many images are being opened.
	opening int
}

// imageRead is images to read, for a task or for the row of a title.
type imageRead struct {
	to  attachTarget
	row *inlineEdit // nil for a task
	// text is the paste to read, "" for the clipboard; step is its place in
	// what was typed on row, said the bar's message when it came, and asked
	// when that was.
	text  string
	step  *editStep
	said  string
	asked time.Time
}

// attachTarget is the task that was under the cursor. ref names it once it is
// gone.
type attachTarget struct{ id, ref string }

// clipboardMsg says a read of the clipboard ended.
type clipboardMsg struct {
	img picture.Prepared
	err error
}

// pastedMsg says a paste was looked at; with no images and no error it is not
// image files.
type pastedMsg struct {
	imgs []picture.Prepared
	err  error
}

// openedMsg says the viewer was started for the images, or was not.
type openedMsg struct{ err error }

// pasteDelay is how long a paste is looked at before the bar says so: most turn
// out to be text at once, and the bar would flicker.
const pasteDelay = 150 * time.Millisecond

const (
	finishTitle  = "finish the title first, then ctrl+v"
	readingPaste = "reading the pasted files…"
)

// imageText is the bar's text while something runs or images are held, "" while
// there is neither.
func (m *Model) imageText() string {
	w := &m.images
	for _, r := range w.clipboard {
		if m.awaited(r) {
			return "reading the clipboard…"
		}
	}
	if slices.ContainsFunc(w.pastes, m.isSlow) {
		return readingPaste
	}
	if e := m.edit; e != nil && !e.gone {
		if e.then != "" {
			return readingPaste
		}
		if n := len(e.held); n > 0 {
			return fmt.Sprintf("%d %s, added on enter", n, imageNoun(n))
		}
	}
	if w.opening > 0 {
		return fmt.Sprintf("opening %d %s…", w.opening, imageNoun(w.opening))
	}
	return ""
}

func imageNoun(n int) string {
	if n == 1 {
		return "image"
	}
	return "images"
}

// awaited reports whether r still has a place to go: its row may be closed.
func (m *Model) awaited(r imageRead) bool { return r.row == nil || r.row == m.edit }

// isSlow reports whether the paste r has been looked at for so long that the bar
// says so.
func (m *Model) isSlow(r imageRead) bool {
	return m.awaited(r) && m.now().Sub(r.asked) >= pasteDelay
}

// overMsg reports whether a slow paste takes the place of the bar's message,
// which was there before it: a paste is no key press, so it does not clear it.
func (m *Model) overMsg() bool {
	return slices.ContainsFunc(m.images.pastes, func(r imageRead) bool { return r.said == m.msg && m.isSlow(r) })
}

// reading reports whether something for e is not read yet.
func (m *Model) reading(e *inlineEdit) bool {
	for _, reads := range [][]imageRead{m.images.clipboard, m.images.pastes} {
		for _, r := range reads {
			if r.row == e {
				return true
			}
		}
	}
	return false
}

// attachImage attaches the clipboard's image to the cursor's task.
func (m *Model) attachImage() tea.Cmd {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if m.opts.ReadClipboard == nil || t == nil || m.refuseStubs(t) {
		return nil
	}
	return m.askClipboard(imageRead{to: attachTarget{t.ID, render.HeaderRef(t)}})
}

// holdImage holds the clipboard's image for the task whose title is typed on e.
func (m *Model) holdImage(e *inlineEdit) tea.Cmd {
	if m.opts.ReadClipboard == nil {
		return nil
	}
	if e.create == nil {
		m.setStatus(finishTitle, true)
		return nil
	}
	return m.askClipboard(imageRead{row: e})
}

func (m *Model) askClipboard(r imageRead) tea.Cmd {
	m.images.clipboard = append(m.images.clipboard, r)
	if len(m.images.clipboard) > 1 {
		return nil // clipboardRead goes on with it
	}
	return m.readClipboard()
}

// readClipboard starts the first read that is still awaited.
func (m *Model) readClipboard() tea.Cmd {
	reads := &m.images.clipboard
	for len(*reads) > 0 && !m.awaited((*reads)[0]) {
		*reads = (*reads)[1:]
	}
	if len(*reads) == 0 {
		return nil
	}
	read := m.opts.ReadClipboard
	return func() tea.Msg {
		img, err := read()
		return clipboardMsg{img, err}
	}
}

// clipboardRead passes on the image just read and starts the next read.
func (m *Model) clipboardRead(msg clipboardMsg) tea.Cmd {
	r := m.images.clipboard[0]
	m.images.clipboard = m.images.clipboard[1:]
	return tea.Batch(m.imagesRead(r, []picture.Prepared{msg.img}, msg.err), m.readClipboard())
}

// pasteOnTask attaches the image files a paste names to the cursor's task. Any
// other paste does nothing.
func (m *Model) pasteOnTask(text string) tea.Cmd {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if t == nil || !m.mayBeFiles(text) {
		return nil
	}
	return m.askPaste(imageRead{to: attachTarget{t.ID, render.HeaderRef(t)}, text: text, said: m.msg})
}

// pasteInEdit types a paste on the edited row, or holds the image files it
// names.
func (m *Model) pasteInEdit(text string) tea.Cmd {
	e := m.edit
	if e.gone || e.then != "" {
		return nil
	}
	m.clearMsg()
	e.armed = false
	step := &editStep{text: text, open: m.mayBeFiles(text)}
	e.do(step)
	if !step.open {
		return nil
	}
	return m.askPaste(imageRead{row: e, text: text, step: step})
}

func (m *Model) mayBeFiles(text string) bool {
	return m.opts.ReadPasted != nil && desktop.MayBeFiles(text)
}

func (m *Model) askPaste(r imageRead) tea.Cmd {
	r.asked = m.now()
	m.images.pastes = append(m.images.pastes, r)
	var read tea.Cmd
	if len(m.images.pastes) == 1 { // else pasteRead goes on with it
		read = m.readPaste()
	}
	return tea.Batch(read, m.tick(pasteDelay, func(time.Time) tea.Msg { return wakeMsg{} }))
}

// readPaste starts the first look at a paste that is still awaited.
func (m *Model) readPaste() tea.Cmd {
	reads := &m.images.pastes
	for len(*reads) > 0 && !m.awaited((*reads)[0]) {
		*reads = (*reads)[1:]
	}
	if len(*reads) == 0 {
		return nil
	}
	read, text := m.opts.ReadPasted, (*reads)[0].text
	return func() tea.Msg {
		imgs, err := read(text)
		return pastedMsg{imgs, err}
	}
}

// pasteRead passes on what a paste turned out to be and looks at the next.
func (m *Model) pasteRead(msg pastedMsg) tea.Cmd {
	r := m.images.pastes[0]
	m.images.pastes = m.images.pastes[1:]
	files := len(msg.imgs) > 0 || msg.err != nil
	var cmd tea.Cmd
	if r.row != nil {
		r.row.settle(r.step, !files)
	} else if files && m.msg == r.said {
		m.clearMsg() // as the key that attaches does
	}
	if files {
		cmd = m.imagesRead(r, msg.imgs, msg.err)
	} else if r.row != nil {
		cmd = m.finishEdit(r.row)
	}
	return tea.Batch(cmd, m.readPaste())
}

// imagesRead attaches the images just read, or holds them on their row. An
// error leaves the row open, whatever was to happen next.
func (m *Model) imagesRead(r imageRead, imgs []picture.Prepared, err error) tea.Cmd {
	e := r.row
	switch {
	case e == nil && err != nil:
		m.reportImageError(err)
	case e == nil:
		m.attach(r.to, imgs)
	case e != m.edit || e.gone:
	case e.create == nil:
		e.then = ""
		m.setStatus(finishTitle, true)
	case err != nil:
		e.then = ""
		m.setError(err)
	default:
		e.held = append(e.held, imgs...)
		return m.finishEdit(e)
	}
	return nil
}

// attach puts images on a task, wherever the cursor is by now, and reports
// how that went.
func (m *Model) attach(to attachTarget, imgs []picture.Prepared) {
	var added []task.Image
	ref := to.ref
	warning, err := m.commandQuietly(func() (render.Summary, error) {
		named := m.tasksByID([]string{to.id})
		if len(named) == 0 {
			return render.Summary{}, fmt.Errorf("%s not attached: %s left the board", imageNoun(len(imgs)), ref)
		}
		ref = render.HeaderRef(named[0])
		var err error
		added, err = m.src.AttachImages(to.id, imgs)
		return render.Summary{Verb: "attach", Named: named}, err
	})
	m.rebuild()
	if len(added) > 0 { // with an error too: the images are on the task
		m.reportImages(attachedText(added, ref), false)
	}
	if err != nil {
		m.reportImageError(err)
	} else if warning != "" {
		m.reportImages(warning, true)
	}
}

// attachedText says which images are now on the task ref.
func attachedText(added []task.Image, ref string) string {
	numbers := make([]string, len(added))
	for i, im := range added {
		numbers[i] = strconv.Itoa(im.Number)
	}
	return fmt.Sprintf("%s %s attached to %s", imageNoun(len(added)), strings.Join(numbers, ", "), ref)
}

// openImages opens the images of the cursor's task that are here, and names
// the others.
func (m *Model) openImages() tea.Cmd {
	open := m.opts.OpenImages
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if open == nil || t == nil || m.refuseStubs(t) {
		return nil
	}
	if len(t.Images) == 0 {
		m.setStatus(render.HeaderRef(t)+" has no images", false)
		return nil
	}
	if m.images.opening > 0 {
		m.setStatus("already opening images", false)
		return nil
	}
	files, missing, err := m.src.ImageFiles(t.ID, nil)
	if err != nil {
		m.setError(err)
		return nil
	}
	if len(missing) > 0 {
		m.setStatus(missingImages(missing, m.width), true)
	}
	if len(files) == 0 {
		return nil
	}
	m.images.opening = len(files)
	return func() tea.Msg { return openedMsg{open(files)} }
}

func (m *Model) imagesOpened(msg openedMsg) {
	m.images.opening = 0
	if msg.err != nil {
		m.reportImageError(msg.err)
	}
}

// missingImages names each image that is not here, with the reason, in width
// cells if it can: a long name is cut, or left out, before a reason is.
func missingImages(missing []task.MissingImage, width int) string {
	longest := 0
	for _, im := range missing {
		longest = max(longest, ansi.StringWidth(render.StripControl(im.Image.Name)))
	}
	const shortest = 4 // less of a name says nothing
	for most := min(longest, width); ; most-- {
		if most < shortest {
			most = 0
		}
		said := make([]string, len(missing))
		for i, im := range missing {
			name := ansi.Truncate(render.StripControl(im.Image.Name), most, "…")
			which := strings.TrimSpace(fmt.Sprintf("image %d %s", im.Image.Number, name))
			said[i] = which + ": " + render.MissingReason(im.State)
		}
		if s := strings.Join(said, msgSep); most == 0 || ansi.StringWidth(s) <= width {
			return s
		}
	}
}
