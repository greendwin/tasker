package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// wheelBurst is how soon after a notch another event the same way still belongs
// to it.
const wheelBurst = 10 * time.Millisecond

// notch is the last notch of the wheel, as the key it stands for.
type notch struct {
	key string
	at  time.Time
}

// panelNotch is how many lines one notch of the wheel scrolls the panel.
const panelNotch = 3

// wheel applies one notch of the mouse wheel. Over the detail panel it scrolls
// the panel, else it is the up or down key: it moves the cursor, or in move
// mode the placeholder and in the window of images its cursor. With ctrl held
// it is ctrl+up or ctrl+down, and with shift in the tree shift+up or shift+down,
// over the panel too. Many terminals keep the wheel with shift for themselves.
// In the other modes it does nothing. Some terminals send several events at
// once for a notch; only the first of them counts.
func (m *Model) wheel(msg tea.MouseWheelMsg) tea.Cmd {
	ctrl := msg.Mod&tea.ModCtrl != 0
	shift := msg.Mod&tea.ModShift != 0 && !ctrl && m.mode == modeNormal
	button := msg.Button
	if shift {
		// Some systems turn the wheel sideways while Shift is held.
		switch button {
		case tea.MouseWheelLeft:
			button = tea.MouseWheelUp
		case tea.MouseWheelRight:
			button = tea.MouseWheelDown
		}
	}
	k := ""
	switch button {
	case tea.MouseWheelUp:
		k = "up"
	case tea.MouseWheelDown:
		k = "down"
	}
	if k == "" || m.mode != modeNormal && m.mode != modeMove && m.mode != modeOpen {
		return nil
	}
	if ctrl {
		k = "ctrl+" + k
	} else if shift {
		k = "shift+" + k
	}
	if k == m.notch.key && m.now().Sub(m.notch.at) < wheelBurst {
		return nil
	}
	// From when it is done: the rest of the burst waits for that.
	defer func() { m.notch = notch{k, m.now()} }()
	m.dropResult()
	if !ctrl && !shift && m.mode == modeNormal && m.overPanel(msg.X) {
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
