package tui

import tea "charm.land/bubbletea/v2"

// panelNotch is how many lines one notch of the wheel scrolls the panel.
const panelNotch = 3

// wheel applies one notch of the mouse wheel. Over the detail panel it scrolls
// the panel, else it is the up or down key: it moves the cursor, or in move
// mode the placeholder. In the other modes it does nothing.
func (m *Model) wheel(msg tea.MouseWheelMsg) tea.Cmd {
	k := ""
	switch msg.Button {
	case tea.MouseWheelUp:
		k = "up"
	case tea.MouseWheelDown:
		k = "down"
	}
	if k == "" || m.mode != modeNormal && m.mode != modeMove {
		return nil
	}
	m.dropResult()
	if m.mode == modeNormal && m.overPanel(msg.X) {
		m.clearMsg()
		n := panelNotch
		if k == "up" {
			n = -n
		}
		m.scrollDetail(n)
		return nil
	}
	return m.key(k)
}

// overPanel reports whether column x is in the open detail panel.
func (m *Model) overPanel(x int) bool {
	_, panelW := m.layout()
	return m.detail && x >= m.width-panelW
}
