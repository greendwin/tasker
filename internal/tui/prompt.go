package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
)

// prompt is a one-line text input drawn in the status row, edited with
// lineEdit's keys: enter submits and esc or ctrl+c cancels.
type prompt struct {
	label string
	// badge, when set, stands before the input in place of label, drawn as
	// the status bar's badge.
	badge string
	line  lineEdit
	// submit runs on enter with the typed text. The prompt is already closed.
	submit func(string) tea.Cmd
	// editor runs on ctrl+e with the typed text, for a value that wants a
	// real editor. It is nil when the prompt has none. It returns nil when
	// the editor could not start, and the prompt then stays open.
	editor func(string) tea.Cmd
	// change runs after a key or a paste changed the text, with the new text.
	change func(string)
	// complete is what tab can put at pos of the text, nil in a prompt
	// without completion; cycle is the completion under way.
	complete func(text []rune, pos int) offer
	cycle    *cycle
	// cancel runs on esc and ctrl+c, once the prompt is closed. A prompt that
	// has one closes at the first of them, changed text or not.
	cancel func()
	// stays, in a prompt that a key which moves the cursor submits, reports
	// that there is nowhere to move, and the prompt stays open. It is nil in
	// the other prompts, where these keys do nothing.
	stays func() bool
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

// edit runs f, which edits the line, and then change if the text differs.
func (p *prompt) edit(f func()) {
	before := p.line.String()
	f()
	if text := p.line.String(); p.change != nil && text != before {
		p.change(text)
	}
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
	if p.cancel == nil && m.armDiscard(k, &p.armed, p.line.String() != p.orig) {
		return nil
	}
	if p.complete != nil && (k == "tab" || k == "shift+tab") {
		dir := 1
		if k == "shift+tab" {
			dir = -1
		}
		p.tab(dir)
		return nil
	}
	p.cycle = nil
	if p.stays != nil && movesCursor(k) {
		if p.stays() {
			return nil
		}
		m.closePrompt()
		return tea.Batch(p.submit(p.line.String()), m.key(k))
	}
	switch k {
	case "esc", "ctrl+c":
		m.closePrompt()
		if p.cancel != nil {
			p.cancel()
		}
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
		p.edit(func() {
			if !p.line.key(k) {
				p.line.insert(msg.Text)
			}
		})
	}
	return nil
}

// movesCursor reports whether k moves the cursor in the tree and has no
// meaning in a line of text, as home and end have.
func movesCursor(k string) bool {
	switch k {
	case "up", "down", "pgup", "pgdown", "ctrl+up", "ctrl+down", "shift+up", "shift+down":
		return true
	}
	return false
}

// promptText is typed or pasted text made fit for one line: newlines and tabs
// become spaces, and what render never draws is dropped.
func promptText(s string) []rune {
	return []rune(render.StripControl(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, s)))
}

// promptBar is the status row while a prompt is open: the label and the
// input, then the names tab offers in the room that is left, never wider than
// w cells. When label and input do not fit the label is kept and the input
// scrolls, so the cursor stays visible; a label wider than the row is cut.
func (m *Model) promptBar(w int) string {
	p := m.prompt
	label := p.label
	if p.badge != "" {
		label, _ = m.drawBadge(p.badge, m.styles().Mark)
		label += " "
	}
	label = ansi.Truncate(label, w, "")
	row := label + p.line.view(w-ansi.StringWidth(label))
	if offers := p.offersView(m.styles(), w-ansi.StringWidth(row)-len(offerGap)); offers != "" {
		row += offerGap + offers
	}
	return row
}
