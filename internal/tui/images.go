// This file is the images of a task: p attaches the one in the clipboard, o
// opens them. Reading and opening take seconds under WSL, so both run in the
// background; the source is only asked in the update loop.
package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// imageWork is what runs in the background for images.
type imageWork struct {
	// attachTo is a task for each press of the attach key whose image is not
	// read yet, in order. One read runs at a time, for the first.
	attachTo []attachTarget
	// opening is how many images are being opened.
	opening int
}

// attachTarget is the task that was under the cursor. ref names it once it is
// gone.
type attachTarget struct{ id, ref string }

// clipboardMsg says a read of the clipboard ended.
type clipboardMsg struct {
	img picture.Prepared
	err error
}

// openedMsg says the viewer was started for the images, or was not.
type openedMsg struct{ err error }

// text is the bar's text while something runs, "" while nothing does.
func (w *imageWork) text() string {
	switch {
	case len(w.attachTo) > 0:
		return "reading the clipboard…"
	case w.opening == 1:
		return "opening 1 image…"
	case w.opening > 1:
		return fmt.Sprintf("opening %d images…", w.opening)
	}
	return ""
}

// attachImage attaches the clipboard's image to the cursor's task.
func (m *Model) attachImage() tea.Cmd {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if m.opts.ReadClipboard == nil || t == nil || m.refuseStubs(t) {
		return nil
	}
	m.images.attachTo = append(m.images.attachTo, attachTarget{t.ID, render.HeaderRef(t)})
	if len(m.images.attachTo) > 1 {
		return nil // clipboardRead goes on with it
	}
	return m.readClipboard()
}

func (m *Model) readClipboard() tea.Cmd {
	read := m.opts.ReadClipboard
	return func() tea.Msg {
		img, err := read()
		return clipboardMsg{img, err}
	}
}

// clipboardRead attaches the image just read and starts the next read.
func (m *Model) clipboardRead(msg clipboardMsg) tea.Cmd {
	to := m.images.attachTo[0]
	m.images.attachTo = m.images.attachTo[1:]
	if msg.err != nil {
		m.reportError(msg.err)
	} else {
		m.attach(to, msg.img)
	}
	if len(m.images.attachTo) == 0 {
		return nil
	}
	return m.readClipboard()
}

// attach puts an image on a task, wherever the cursor is by now, and reports
// how that went.
func (m *Model) attach(to attachTarget, img picture.Prepared) {
	var added []task.Image
	ref := to.ref
	warning, err := m.commandQuietly(func() (render.Summary, error) {
		named := m.tasksByID([]string{to.id})
		if len(named) == 0 {
			return render.Summary{}, fmt.Errorf("image not attached: %s left the board", ref)
		}
		ref = render.HeaderRef(named[0])
		var err error
		added, err = m.src.AttachImages(to.id, []picture.Prepared{img})
		return render.Summary{Verb: "attach", Named: named}, err
	})
	m.rebuild()
	for _, im := range added { // with an error too: the image is on the task
		m.report(fmt.Sprintf("image %d attached to %s", im.Number, ref), false)
	}
	if err != nil {
		m.reportError(err)
	} else if warning != "" {
		m.report(warning, true)
	}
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
		m.setStatus(missingImages(missing), true)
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
		m.reportError(msg.err)
	}
}

// missingImages names each image that is not here, with the reason.
func missingImages(missing []task.MissingImage) string {
	said := make([]string, len(missing))
	for i, im := range missing {
		which := strings.TrimSpace(fmt.Sprintf("image %d %s", im.Image.Number, render.StripControl(im.Image.Name)))
		said[i] = which + ": " + render.MissingReason(im.State)
	}
	return strings.Join(said, msgSep)
}
