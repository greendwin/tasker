package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// confirmDelay is how long a question's key has to rest before it answers, so
// that a double press or a held key does not.
const confirmDelay = 700 * time.Millisecond

// question is asked in the status row: the key that asked it, pressed again,
// is the only yes.
type question struct {
	badge string
	style func(string) string
	text  string
	key   string
	yes   func()

	// look, when set, gives the text and what the tree draws tasks as while
	// the question is open. Every rebuild calls it.
	look func() (text string, as map[string]task.Status)
	as   map[string]task.Status

	// pressed is when key was last pressed. waking is whether the model still
	// has to be woken up once it answers.
	pressed time.Time
	waking  bool
}

// wakeMsg only makes the program draw the model again.
type wakeMsg struct{}

// confirm opens q. Nothing is written until it is answered.
func (m *Model) confirm(q *question) {
	m.mode, m.question = modeConfirm, q
	m.waitForAnswer()
	m.rebuild()
}

// waitForAnswer starts the wait of the open question's key.
func (m *Model) waitForAnswer() {
	m.question.pressed, m.question.waking = m.now(), true
}

// answers reports whether the open question's key has waited long enough.
func (m *Model) answers() bool { return m.now().Sub(m.question.pressed) >= confirmDelay }

// wake is the command that redraws the bar once the open question's key
// answers, nil when that is under way already or there is no question.
func (m *Model) wake() tea.Cmd {
	if m.question == nil || !m.question.waking {
		return nil
	}
	m.question.waking = false
	return tea.Tick(confirmDelay, func(time.Time) tea.Msg { return wakeMsg{} })
}

// confirmKey applies one key press to the open question. A key that is not its
// own does nothing, and its own one pressed too early waits again.
func (m *Model) confirmKey(k string) tea.Cmd {
	switch q := m.question; k {
	case "ctrl+c":
		return m.quit()
	case "esc":
		m.closeQuestion()
	case q.key:
		if !m.answers() {
			m.waitForAnswer()
			return nil
		}
		m.closeQuestion()
		q.yes()
	}
	return nil
}

func (m *Model) closeQuestion() {
	m.mode, m.question = modeNormal, nil
	m.rebuild()
}

// questionBar is the open question as the status row draws it, in at most w
// cells.
func (m *Model) questionBar(w int) string {
	st, q := m.styles(), m.question
	badge, _ := m.drawBadge(q.badge, q.style)
	key := []hint{{q.key, "again"}}
	yes := hintLine(st, key)
	if !m.answers() {
		yes = st.Count(hintLine(render.NewStyles(false), key))
	}
	row := badge + hintSep + q.text + hintSep + yes + hintSep + hintLine(st, []hint{{"esc", "cancel"}})
	return ansi.Truncate(row, w, "…")
}
