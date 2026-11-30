package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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
		m.status = "reload failed: " + strings.TrimPrefix(err.Error(), "tasker: ")
	} else {
		m.status = ""
		m.rebuild()
	}
	return waitForChange(m.src.Changed())
}

// statusRight is the status bar's right-hand text, already styled: a reload
// error, or else the count of repairs the board made for display.
func (m *Model) statusRight() (text string, width int) {
	st := m.styles()
	if m.status != "" {
		return st.Warn(m.status), ansi.StringWidth(m.status)
	}
	if n := len(m.src.Board().Repairs); n > 0 {
		s := fmt.Sprintf("%d repaired for display", n)
		return st.Count(s), len(s)
	}
	return "", 0
}
