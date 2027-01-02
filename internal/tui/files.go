// This file is the files of a task: p attaches what the clipboard holds, a
// paste of paths those files, o opens the images. On the row of a new task the
// files are held until it is made. Reading and opening take seconds under WSL,
// so both run in the background; the source is only asked in the update loop.
package tui

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// fileWork is what runs in the background for files.
type fileWork struct {
	// clipboard and pastes are what was asked for and is not read yet, in
	// order. One read of each runs at a time, for the first; a slow clipboard
	// does not hold up a paste, which may be text.
	clipboard, pastes []fileRead
	// opening is how many images are being opened.
	opening int
	// said is the bar's text from the key that opened them, "" for none: a
	// viewer that fails clears it, if it is still there, to be seen.
	said string
}

// fileRead is files to read, for a task or for the row of a title.
type fileRead struct {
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
	files []attachment.Prepared
	err   error
}

// pastedMsg says a paste was looked at; with no files and no error it is not
// paths of files.
type pastedMsg struct {
	files []attachment.Prepared
	err   error
}

// openedMsg says the viewer was started for the images, or was not.
type openedMsg struct{ err error }

// pasteDelay is how long a paste is looked at before the bar says so: most turn
// out to be text at once, and the bar would flicker.
const pasteDelay = 150 * time.Millisecond

const (
	finishTitle  = "finish the title first, then ctrl+v"
	readingPaste = "reading the pasted files…"
	notHere      = "no such file on this machine; try to drag it here"
)

// fileText is the bar's text while something runs or files are held, "" while
// there is neither.
func (m *Model) fileText() string {
	text, _ := m.fileState()
	return text
}

// fileState is fileText and whether it says what runs, rather than what is held.
func (m *Model) fileState() (text string, runs bool) {
	w := &m.files
	for _, r := range w.clipboard {
		if m.awaited(r) {
			return "reading the clipboard…", true
		}
	}
	if slices.ContainsFunc(w.pastes, m.isSlow) {
		return readingPaste, true
	}
	if e := m.edit; e != nil && !e.gone {
		if e.then != "" {
			return readingPaste, true
		}
		if n := len(e.held); n > 0 {
			return fmt.Sprintf("%d %s, added on enter", n, render.FileNoun(n, allImages(e.held, attachment.Prepared.IsImage))), false
		}
	}
	if w.opening > 0 {
		return fmt.Sprintf("opening %d %s…", w.opening, render.FileNoun(w.opening, true)), true
	}
	return "", false
}

// allImages reports whether every one of files is an image.
func allImages[T any](files []T, isImage func(T) bool) bool {
	return !slices.ContainsFunc(files, func(f T) bool { return !isImage(f) })
}

// awaited reports whether r still has a place to go: its row may be closed.
func (m *Model) awaited(r fileRead) bool { return r.row == nil || r.row == m.edit }

// isSlow reports whether the paste r has been looked at for so long that the bar
// says so.
func (m *Model) isSlow(r fileRead) bool {
	return m.awaited(r) && m.now().Sub(r.asked) >= pasteDelay
}

// overMsg reports whether a slow paste takes the place of the bar's message,
// which was there before it: a paste is no key press, so it does not clear it.
func (m *Model) overMsg() bool {
	return slices.ContainsFunc(m.files.pastes, func(r fileRead) bool { return r.said == m.msg && m.isSlow(r) })
}

// unreadFiles is what a quit says of the files it would lose, "" for none. What
// is read and only waits for a question is not lost (see handle).
func (m *Model) unreadFiles() string {
	clipboard, pastes := m.files.clipboard, m.files.pastes
	for _, msg := range m.late {
		switch msg.(type) {
		case clipboardMsg:
			clipboard = clipboard[1:]
		case pastedMsg:
			pastes = pastes[1:]
		}
	}
	switch {
	case slices.ContainsFunc(clipboard, m.awaited):
		return "still reading the clipboard; again to quit without it"
	case slices.ContainsFunc(pastes, m.awaited):
		return "still reading the pasted files; again to quit without them"
	}
	return ""
}

// stay takes back what quit said, as what is being read has changed.
func (m *Model) stay() {
	if m.leaving != "" && m.msg == m.leaving {
		m.clearMsg()
	}
	m.leaving = ""
}

// reading reports whether something for e is not read yet.
func (m *Model) reading(e *inlineEdit) bool {
	for _, reads := range [][]fileRead{m.files.clipboard, m.files.pastes} {
		for _, r := range reads {
			if r.row == e {
				return true
			}
		}
	}
	return false
}

// attachFile attaches what the clipboard holds to the cursor's task.
func (m *Model) attachFile() tea.Cmd {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if m.opts.ReadClipboard == nil || t == nil || m.refuseStubs(t) {
		return nil
	}
	return m.askClipboard(fileRead{to: attachTarget{t.ID, render.HeaderRef(t)}})
}

// holdFile holds what the clipboard holds for the task whose title is typed on e.
func (m *Model) holdFile(e *inlineEdit) tea.Cmd {
	if m.opts.ReadClipboard == nil {
		return nil
	}
	if e.create == nil {
		m.setStatus(finishTitle, true)
		return nil
	}
	return m.askClipboard(fileRead{row: e})
}

func (m *Model) askClipboard(r fileRead) tea.Cmd {
	return m.queueRead(&m.files.clipboard, r, m.readClipboard)
}

// queueRead puts r last in reads. Unless one of them is being read already, which goes
// on with r, it starts the first by next.
func (m *Model) queueRead(reads *[]fileRead, r fileRead, next func() tea.Cmd) tea.Cmd {
	*reads = append(*reads, r)
	if len(*reads) > 1 {
		return nil
	}
	return next()
}

// nextRead drops the reads that are no longer awaited from the front and gives
// the first that is; ok is false when there is none.
func (m *Model) nextRead(reads *[]fileRead) (r fileRead, ok bool) {
	for len(*reads) > 0 && !m.awaited((*reads)[0]) {
		*reads = (*reads)[1:]
	}
	if len(*reads) == 0 {
		return fileRead{}, false
	}
	return (*reads)[0], true
}

// taken takes the read that has just ended off reads.
func taken(reads *[]fileRead) fileRead {
	r := (*reads)[0]
	*reads = (*reads)[1:]
	return r
}

// readClipboard starts the first read of the clipboard that is still awaited.
func (m *Model) readClipboard() tea.Cmd {
	if _, ok := m.nextRead(&m.files.clipboard); !ok {
		return nil
	}
	read := m.opts.ReadClipboard
	return func() tea.Msg {
		files, err := read()
		return clipboardMsg{files, err}
	}
}

// clipboardRead passes on what was just read and starts the next read.
func (m *Model) clipboardRead(msg clipboardMsg) tea.Cmd {
	m.stay()
	r := taken(&m.files.clipboard)
	return tea.Batch(m.filesRead(r, msg.files, msg.err), m.readClipboard())
}

// pasteOnTask attaches the files a paste names to the cursor's task. Paths of
// no files here are reported; any other paste does nothing.
func (m *Model) pasteOnTask(text string) tea.Cmd {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if t == nil || !m.mayBeFiles(text) {
		return nil
	}
	return m.askPaste(fileRead{to: attachTarget{t.ID, render.HeaderRef(t)}, text: text, said: m.msg})
}

// pasteInEdit types a paste on the edited row, or holds the files it names.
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
	return m.askPaste(fileRead{row: e, text: text, step: step})
}

func (m *Model) mayBeFiles(text string) bool {
	return m.opts.ReadPasted != nil && desktop.MayBeFiles(text)
}

func (m *Model) askPaste(r fileRead) tea.Cmd {
	r.asked = m.now()
	return tea.Batch(m.queueRead(&m.files.pastes, r, m.readPaste), m.tick(pasteDelay, func(time.Time) tea.Msg { return wakeMsg{} }))
}

// readPaste starts the first look at a paste that is still awaited.
func (m *Model) readPaste() tea.Cmd {
	r, ok := m.nextRead(&m.files.pastes)
	if !ok {
		return nil
	}
	read := m.opts.ReadPasted
	return func() tea.Msg {
		files, err := read(r.text)
		return pastedMsg{files, err}
	}
}

// pasteRead passes on what a paste turned out to be and looks at the next.
func (m *Model) pasteRead(msg pastedMsg) tea.Cmd {
	m.stay()
	r := taken(&m.files.pastes)
	// A terminal on another machine pastes the path of a file that is there.
	elsewhere := errors.Is(msg.err, desktop.ErrNotHere)
	isFiles := len(msg.files) > 0 || msg.err != nil && !elsewhere
	var cmd tea.Cmd
	if r.row != nil {
		r.row.settle(r.step, !isFiles)
	} else if (isFiles || elsewhere) && m.msg == r.said {
		m.clearMsg() // as the key that attaches does
	}
	if isFiles {
		cmd = m.filesRead(r, msg.files, msg.err)
	} else if r.row != nil {
		cmd = m.finishEdit(r.row)
	} else if elsewhere && !(m.resultUnread() && strings.HasSuffix(m.sync.result.Text, notHere)) {
		m.reportFiles(notHere, true)
	}
	return tea.Batch(cmd, m.readPaste())
}

// filesRead attaches the files just read, or holds them on their row. An
// error leaves the row open, whatever was to happen next.
func (m *Model) filesRead(r fileRead, files []attachment.Prepared, err error) tea.Cmd {
	e := r.row
	switch {
	case e == nil && err != nil:
		m.reportFileError(err)
	case e == nil:
		m.attach(r.to, files)
	case e != m.edit || e.gone:
	case e.create == nil:
		e.then = ""
		m.setStatus(finishTitle, true)
	case err != nil:
		e.then = ""
		m.setError(err)
	default:
		e.held = append(e.held, files...)
		return m.finishEdit(e)
	}
	return nil
}

// attach puts files on a task, wherever the cursor is by now, and reports
// how that went.
func (m *Model) attach(to attachTarget, files []attachment.Prepared) {
	var added []task.File
	ref := to.ref
	warning, err := m.commandQuietly(func() (render.Summary, error) {
		named := m.tasksByID([]string{to.id})
		if len(named) == 0 {
			return render.Summary{}, fmt.Errorf("%s not attached: %s left the board", render.FileNoun(len(files), allImages(files, attachment.Prepared.IsImage)), ref)
		}
		ref = render.HeaderRef(named[0])
		var err error
		added, err = m.src.AttachFiles(to.id, files)
		return render.Summary{Verb: "attach", Named: named}, err
	})
	m.rebuild()
	if len(added) > 0 { // with an error too: the files are on the task
		m.reportFiles(attachedText(added, ref), false)
	}
	if err != nil {
		m.reportFileError(err)
	} else if warning != "" {
		m.reportFiles(warning, true)
	}
}

// attachedText says which files are now on the task ref.
func attachedText(added []task.File, ref string) string {
	numbers := make([]string, len(added))
	for i, f := range added {
		numbers[i] = strconv.Itoa(f.Number)
	}
	return fmt.Sprintf("%s %s attached to %s", render.FileNoun(len(added), allImages(added, task.File.IsImage)), strings.Join(numbers, ", "), ref)
}

// openFiles opens the image of the cursor's task that is here, or asks which
// one when there are several. The bar counts
// the other files that are here, which no viewer takes, and names those that are
// not here, other files only when they were not cleaned up.
func (m *Model) openFiles() tea.Cmd {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if m.opts.OpenImages == nil || t == nil || m.refuseStubs(t) {
		return nil
	}
	if len(t.Files) == 0 {
		m.setStatus(render.HeaderRef(t)+" has no files", false)
		return nil
	}
	if m.files.opening > 0 {
		m.setStatus("already opening images", false)
		return nil
	}
	files, missing, err := m.src.Files(t.ID, nil)
	if err != nil {
		m.setError(err)
		return nil
	}
	var images []task.FileContent
	var lost []task.MissingFile
	others := 0
	for _, f := range files {
		if f.IsImage() {
			images = append(images, f)
		} else {
			others++
		}
	}
	for _, f := range missing {
		if f.File.IsImage() || f.State != task.FileCleaned {
			lost = append(lost, f)
		}
	}
	m.files.said = ""
	if text := notOpened(render.HeaderRef(t), others, lost, m.width); text != "" {
		m.setStatus(text, true)
		m.files.said = text
	} else if len(images) == 0 {
		m.setStatus(render.HeaderRef(t)+" has no images to open", false)
	}
	if len(images) > 1 {
		m.pickImage(render.HeaderRef(t), images)
		return nil
	}
	return m.viewImages(images)
}

// notOpened is what the bar says of the files that are not opened: the count of
// the other files, then those that are not here, in width cells if it can.
func notOpened(ref string, others int, lost []task.MissingFile, width int) string {
	var said string
	if others > 0 {
		said = fmt.Sprintf("%d other %s not opened; tasker files %s --save", others, render.FileNoun(others, false), ref)
	}
	if len(lost) == 0 {
		return said
	}
	if said == "" {
		return missingFiles(lost, width)
	}
	return said + msgSep + missingFiles(lost, width-ansi.StringWidth(said+msgSep))
}

func (m *Model) filesOpened(msg openedMsg) {
	m.files.opening = 0
	if msg.err != nil {
		if m.files.said != "" && m.msg == m.files.said {
			m.clearMsg()
		}
		m.reportFileError(msg.err)
	}
}

// missingFiles names each of the files missing, with the reason, in width
// cells if it can: a long name is cut, or left out, before a reason is.
func missingFiles(missing []task.MissingFile, width int) string {
	longest := 0
	for _, f := range missing {
		longest = max(longest, ansi.StringWidth(render.StripControl(f.File.Name)))
	}
	const shortest = 4 // less of a name says nothing
	for most := min(longest, width); ; most-- {
		if most < shortest {
			most = 0
		}
		said := make([]string, len(missing))
		for i, f := range missing {
			name := ansi.Truncate(render.StripControl(f.File.Name), most, "…")
			which := strings.TrimSpace(fmt.Sprintf("%s %d %s", render.FileNoun(1, f.File.IsImage()), f.File.Number, name))
			said[i] = which + ": " + render.MissingReason(f)
		}
		if s := strings.Join(said, msgSep); most == 0 || ansi.StringWidth(s) <= width {
			return s
		}
	}
}
