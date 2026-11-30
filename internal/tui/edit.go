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
}

// editExternally writes text to a temporary file and hands the terminal to the
// editor. The result comes back as an editedMsg. When the editor cannot start
// it shows why and returns nil, so the caller can leave everything as it was.
func (m *Model) editExternally(text string, done func(text string)) tea.Cmd {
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
	return m.exec(f.Cmd(m.opts.Editor), func(err error) tea.Msg {
		return editedMsg{file: f, err: err, done: done}
	})
}

// editorFailed is err as the status bar reports an editor that did not run or
// failed: "editor failed: " and the cause, without its own "tasker: ".
func editorFailed(err error) error {
	return fmt.Errorf("editor failed: %s", strings.TrimPrefix(err.Error(), "tasker: "))
}

// edited finishes an editor session. The temporary file is removed on every
// path. A failed editor writes nothing, and neither does one that left the
// text as it was (done decides that), which covers an editor that returns at
// once, such as code without --wait.
func (m *Model) edited(msg editedMsg) {
	defer msg.file.Remove()
	if msg.err != nil {
		m.setError(editorFailed(msg.err))
		return
	}
	text, err := msg.file.Read()
	if err != nil {
		m.setError(err)
		return
	}
	msg.done(text)
}

// editDescription opens the cursor task's description in the editor and
// writes it back when it changed.
func (m *Model) editDescription() tea.Cmd {
	t := m.src.Board().Tasks[m.cursorLine().TaskID]
	if t == nil {
		return nil
	}
	return m.editExternally(t.Description, func(text string) {
		if text == editor.Clean(t.Description) {
			return
		}
		_, err := m.src.Edit(t.ID, nil, &text)
		m.rebuild()
		if err != nil {
			m.setError(err)
		}
	})
}
