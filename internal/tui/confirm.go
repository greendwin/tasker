package tui

import (
	"maps"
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

	// look gives the text and what the tree draws tasks as while the question
	// is open, and whether the board still has what it is about; if not, the
	// question closes. Every rebuild calls it.
	look func() (text string, as map[string]task.Status, there bool)
	as   map[string]task.Status

	// pressed is when key was last pressed. waking is whether the model still
	// has to be woken up once it answers.
	pressed time.Time
	waking  bool
}

// resting is the key of a question that closed and when it was last pressed.
// Until it has rested for confirmDelay it does nothing, so that one press too
// many does not act on what the answer left. Another key ends the rest.
type resting struct {
	key     string
	pressed time.Time
}

// rests reports whether k is to be ignored as the key of the question that
// just closed.
func (m *Model) rests(k string) bool {
	if m.mode != modeNormal || k != m.resting.key || m.now().Sub(m.resting.pressed) >= confirmDelay {
		m.resting = resting{}
		return false
	}
	m.resting.pressed = m.now()
	return true
}

// wakeMsg only makes the program draw the model again.
type wakeMsg struct{}

// questionGone is said when an open question closes because the board changed.
const questionGone = "the task is no longer in the tree, nothing changed"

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
		m.resting = resting{q.key, m.now()}
		q.yes()
	}
	return nil
}

func (m *Model) closeQuestion() {
	m.mode, m.question = modeNormal, nil
	m.rebuild()
}

// lookAgain has the open question look at the board b, before its tree is
// built. It closes when the tree no longer has a task it is about.
func (m *Model) lookAgain(b *task.Board) {
	q := m.question
	if q == nil {
		return
	}
	// look goes by the rows, so those must be the board's.
	was := q.as
	q.as = nil
	m.lines = render.Lines(b, m.visibility(m.filterMatch()), render.Options{})
	var there bool
	said := q.text
	if q.text, q.as, there = q.look(); there {
		if q.text != said || !maps.Equal(q.as, was) { // not read yet
			m.waitForAnswer()
		}
		return
	}
	m.mode, m.question = modeNormal, nil
	m.resting = resting{q.key, m.now()}
	m.setStatus(questionGone, true)
}

// questionBar is the open question as the status row draws it, in at most w
// cells. What does not fit is cut from its text, then the badge goes: the keys say how to answer.
func (m *Model) questionBar(w int) string {
	st, q := m.styles(), m.question
	badge, _ := m.drawBadge(q.badge, q.style)
	key := []hint{{q.key, "again"}}
	yes := hintLine(st, key)
	if !m.answers() {
		yes = st.Count(hintLine(render.NewStyles(false), key))
	}
	keys := yes + hintSep + hintLine(st, []hint{{"esc", "cancel"}})
	if ansi.StringWidth(badge+hintSep+keys) > w {
		return ansi.Truncate(keys, w, "…")
	}
	keys = hintSep + keys
	if room := w - ansi.StringWidth(badge+hintSep+keys); room > 1 {
		badge += hintSep + ansi.Truncate(q.text, room, "…")
	}
	return badge + keys
}
