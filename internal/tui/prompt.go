package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// prompt is a one-line text input drawn in the status row, edited with
// lineEdit's keys: enter submits and esc or ctrl+c cancels.
type prompt struct {
	label string
	line  lineEdit
	// submit runs on enter with the typed text. The prompt is already closed.
	submit func(string) tea.Cmd
	// editor runs on ctrl+e with the typed text, for a value that wants a
	// real editor. It is nil when the prompt has none. It returns nil when
	// the editor could not start, and the prompt then stays open.
	editor func(string) tea.Cmd
	// orig is the text the prompt opened with; armed is set by the first
	// esc over changed text, and the next esc discards it.
	orig  string
	armed bool
}

// discardHint is shown after the first esc over changed text.
const discardHint = "esc again to discard"

// ask opens p in the status row. Until it closes, no key has its normal
// meaning.
func (m *Model) ask(p prompt) {
	p.orig = p.line.String()
	m.mode, m.prompt = modePrompt, &p
}

// closePrompt returns to normal keys.
func (m *Model) closePrompt() {
	m.mode, m.prompt = modeNormal, nil
}

// armDiscard is the double-esc guard shared by the prompt and the edit box:
// the first esc or ctrl+c over changed text arms the discard and shows the
// hint (it reports true: the key is spent); any other key clears it.
func (m *Model) armDiscard(k string, armed *bool, changed bool) bool {
	if k != "esc" && k != "ctrl+c" {
		*armed = false
		return false
	}
	if *armed || !changed {
		return false
	}
	*armed = true
	m.setStatus(discardHint, false)
	return true
}

// promptKey applies one key press to the open prompt. Every key is consumed,
// q included.
func (m *Model) promptKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.prompt
	k := msg.String()
	if m.armDiscard(k, &p.armed, p.line.String() != p.orig) {
		return nil
	}
	switch k {
	case "esc", "ctrl+c":
		m.closePrompt()
	case "enter":
		m.closePrompt()
		if p.submit != nil {
			return p.submit(p.line.String())
		}
	case "ctrl+e":
		// The prompt closes only once the editor is on its way. When it
		// cannot start, editor has shown why, and the prompt stays open with
		// its text, so nothing typed is lost.
		if p.editor != nil {
			if cmd := p.editor(p.line.String()); cmd != nil {
				m.closePrompt()
				return cmd
			}
		}
	default:
		if !p.line.key(msg.String()) {
			p.line.insert(msg.Text)
		}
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

// promptBar is the status row while a prompt is open: the label and the
// input, never wider than the window. When both do not fit the label is kept
// and the input scrolls, so the cursor stays visible; a label wider than the
// row is cut.
func (m *Model) promptBar() string {
	p := m.prompt
	label := ansi.Truncate(p.label, m.width, "")
	return label + p.line.view(m.width-ansi.StringWidth(label))
}
