package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
)

// changedMsg says the stored tasks changed.
type changedMsg struct{}

// waitForChange waits for the next signal on ch. A nil channel never
// changes, so there is nothing to wait for.
func waitForChange(ch <-chan struct{}) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		<-ch
		return changedMsg{}
	}
}

// reload rereads the board. A failure keeps the board as it was and says so
// in the status bar; either way the model waits for the next change.
func (m *Model) reload() tea.Cmd {
	if err := m.src.Reload(); err != nil {
		m.status = "reload failed: " + oneLine(strings.TrimPrefix(err.Error(), "tasker: "))
	} else {
		m.status = ""
		m.rebuild()
	}
	return tea.Batch(waitForChange(m.src.Changed()), m.requestCount())
}

// statusRight is the status bar's right-hand text, already styled: a transient
// message, the work on files or a result from the background, a reload error,
// the running sync, the unreadable tasks, the unsynced count, the count of
// repairs the board made for display, or else the newer version.
func (m *Model) statusRight() (text string, width int) {
	st := m.styles()
	if m.msg != "" && !m.overMsg() {
		if m.msgWarn {
			return st.Warn(m.msg), ansi.StringWidth(m.msg)
		}
		return st.Count(m.msg), ansi.StringWidth(m.msg)
	}
	if s, runs := m.fileState(); runs {
		return m.spinning(s)
	} else if s != "" {
		return st.Count(s), ansi.StringWidth(s)
	}
	if m.resultShown() {
		r := m.sync.result
		if r.Warn {
			return st.Warn(r.Text), ansi.StringWidth(r.Text)
		}
		return st.Count(r.Text), ansi.StringWidth(r.Text)
	}
	if m.status != "" {
		return st.Warn(m.status), ansi.StringWidth(m.status)
	}
	if m.sync.running {
		return m.spinning(m.syncingText())
	}
	if s := render.UnreadableStatus(m.src.Board()); s != "" {
		return st.Warn(s), ansi.StringWidth(s)
	}
	if m.sync.unsynced > 0 {
		s := m.unsyncedText()
		return st.Count(s), len(s)
	}
	if n := len(m.src.Board().Repairs); n > 0 {
		s := fmt.Sprintf("%d repaired for display", n)
		return st.Count(s), len(s)
	}
	if v := m.newVersion; v != "" {
		s := v + " available"
		return st.Count(s), ansi.StringWidth(s)
	}
	return "", 0
}

// works reports whether work that the user asked for runs in the background,
// which the bar shows with a spinner.
func (m *Model) works() bool {
	_, runs := m.fileState()
	return runs || m.sync.running
}

// spinning is the bar's text for such work, behind the spinner.
func (m *Model) spinning(text string) (string, int) {
	text = spinnerAt(m.spin) + " " + text
	return m.styles().Progress(text), ansi.StringWidth(text)
}

// oneLine makes an error fit the status bar: its lines joined with "; " and
// every other control character removed, so it can neither add a screen line
// nor emit an escape sequence.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " ; ")), " ")
	s = strings.ReplaceAll(s, " ; ", "; ")
	return strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return -1
		}
		return r
	}, s)
}
