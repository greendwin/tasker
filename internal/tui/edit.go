package tui

import (
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/editor"
)

// editedMsg reports that the editor has exited. done receives the text the
// editor left, once the file has been read and removed.
type editedMsg struct {
	file *editor.File
	err  error
	done func(text string)
	// failed runs instead of done, once the error is on the bar; it may be nil.
	failed func()
}

// editExternally writes text to a temporary file and hands the terminal to the
// editor. The result comes back as an editedMsg. When the editor cannot start
// it shows why and returns nil, so the caller can leave everything as it was.
func (m *Model) editExternally(text string, done func(text string), failed func()) tea.Cmd {
	if m.opts.Editor == nil {
		err := m.opts.EditorErr
		if err == nil {
			err = errors.New("no editor configured")
		}
		m.setError(editorFailed(err))
		return nil
	}
	f, err := editor.NewFile(text)
	if err != nil {
		m.setError(editorFailed(err))
		return nil
	}
	m.shift = false // the editor takes the keyboard, and the release with it
	return m.exec(f.Cmd(m.opts.Editor), func(err error) tea.Msg {
		return editedMsg{file: f, err: err, done: done, failed: failed}
	})
}

// editorFailed is err as the status bar reports an editor that did not run or
// failed: "editor failed: " and the cause, without its own "tasker: ". An
// editor that is not found keeps the CLI's own message, which already says
// what to do.
func editorFailed(err error) error {
	if errors.Is(err, editor.ErrEditorNotFound) {
		return err
	}
	return fmt.Errorf("editor failed: %s", strings.TrimPrefix(err.Error(), "tasker: "))
}

// edited finishes an editor session. The temporary file is removed on every
// path. A failed editor writes nothing, and neither does one that left the
// text as it was (done decides that), which covers an editor that returns at
// once, such as code without --wait.
func (m *Model) edited(msg editedMsg) {
	defer msg.file.Remove()
	var text string
	err := msg.err
	if err != nil {
		err = editorFailed(err)
	} else {
		text, err = msg.file.Read()
	}
	if err == nil {
		msg.done(text)
		return
	}
	m.setError(err)
	if msg.failed != nil {
		msg.failed()
	}
}

// editTask opens the cursor task in the editor as editor.TaskText and writes
// back whichever of title and description changed. A text without a "# "
// line leaves the title as it was.
func (m *Model) editTask() tea.Cmd {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if t == nil || m.refuseStubs(t) {
		return nil
	}
	id := t.ID
	return m.editExternally(editor.TaskText(t.Title, t.Description), func(text string) {
		m.saveTaskText(id, text)
	}, nil)
}

// saveTaskText writes back whichever of title and description the editor
// text changed, against the task as the board has it now. A text without a
// "# " line leaves the title as it was.
func (m *Model) saveTaskText(id, text string) {
	t := m.src.Board().Tasks[id]
	if t == nil {
		m.setStatus(taskLeft, true)
		return
	}
	newTitle, hasTitle, newDesc := editor.ParseTaskText(text)
	var title, desc *string
	if hasTitle && newTitle != t.Title {
		title = &newTitle
	}
	if newDesc != editor.Clean(t.Description) {
		desc = &newDesc
	}
	if title == nil && desc == nil {
		return
	}
	err := m.writeEdit(t.ID, title, desc)
	m.rebuild()
	if err != nil {
		m.setError(err)
	}
}
