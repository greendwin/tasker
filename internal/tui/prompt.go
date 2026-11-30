package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// prompt is a one-line text input drawn in the status row. Its editing is
// deliberately minimal: text is appended, backspace deletes a rune, ctrl+u
// clears, enter submits and esc or ctrl+c cancels.
type prompt struct {
	label string
	input []rune
	// submit runs on enter with the typed text. The prompt is already closed.
	submit func(string) tea.Cmd
	// editor runs on ctrl+e with the typed text, for a value that wants a
	// real editor. It is nil when the prompt has none. It returns nil when
	// the editor could not start, and the prompt then stays open.
	editor func(string) tea.Cmd
}

// ask opens p in the status row. Until it closes, no key has its normal
// meaning.
func (m *Model) ask(p prompt) {
	m.mode, m.prompt = modePrompt, &p
}

// closePrompt returns to normal keys.
func (m *Model) closePrompt() {
	m.mode, m.prompt = modeNormal, nil
}

// promptKey applies one key press to the open prompt. Every key is consumed,
// q included.
func (m *Model) promptKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.prompt
	switch msg.String() {
	case "esc", "ctrl+c":
		m.closePrompt()
	case "enter":
		m.closePrompt()
		if p.submit != nil {
			return p.submit(string(p.input))
		}
	case "ctrl+e":
		// The prompt closes only once the editor is on its way. When it
		// cannot start, editor has shown why, and the prompt stays open with
		// its text, so nothing typed is lost.
		if p.editor != nil {
			if cmd := p.editor(string(p.input)); cmd != nil {
				m.closePrompt()
				return cmd
			}
		}
	case "ctrl+u":
		p.input = nil
	case "backspace":
		if n := len(p.input); n > 0 {
			p.input = p.input[:n-1]
		}
	default:
		p.input = append(p.input, promptText(msg.Text)...)
	}
	return nil
}

// promptText is typed or pasted text made fit for one line: newlines and tabs
// become spaces, and every other control character is dropped.
func promptText(s string) []rune {
	return []rune(strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case r < 0x20 || (r >= 0x7f && r <= 0x9f):
			return -1
		}
		return r
	}, s))
}

// promptBar is the status row while a prompt is open: the label and the end
// of the input, never wider than the window. When both do not fit the label
// is kept and the input scrolls, so the last typed rune stays visible; a
// label wider than the row is cut.
func (m *Model) promptBar() string {
	p := m.prompt
	label := ansi.Truncate(p.label, m.width, "")
	room := m.width - ansi.StringWidth(label)
	var tail []rune
	for i := len(p.input) - 1; i >= 0; i-- {
		w := ansi.StringWidth(string(p.input[i]))
		if w > room {
			break
		}
		room -= w
		tail = append(tail, p.input[i])
	}
	for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
		tail[i], tail[j] = tail[j], tail[i]
	}
	return label + string(tail)
}
