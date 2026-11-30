package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// asked opens a prompt on a fresh model and records what it submits.
func asked(t *testing.T, w int) (m *Model, got *string) {
	t.Helper()
	m = sized(New(source(standardBoard(t)), Options{}), w, 6)
	got = new(string)
	m.ask(prompt{label: "x: ", submit: func(s string) tea.Cmd {
		*got = s
		return nil
	}})
	return m, got
}

func TestPromptEditing(t *testing.T) {
	m, got := asked(t, 40)
	send(m, "a", "b", "backspace", "q")
	m.Update(tea.PasteMsg{Content: "x\ny"})
	send(m, "漢")
	if row := statusRow(m); row != "x: aq"+"x y漢" {
		t.Fatalf("row = %q", row)
	}
	send(m, "backspace", "backspace", "backspace", "backspace", "backspace", "漢")
	send(m, "enter")
	if *got != "a漢" {
		t.Errorf("submitted %q, want %q", *got, "a漢")
	}
	if m.mode != modeNormal {
		t.Errorf("mode = %v after enter", m.mode)
	}

	m, got = asked(t, 40)
	send(m, "a", "b", "ctrl+u", "c", "enter")
	if *got != "c" {
		t.Errorf("after ctrl+u submitted %q, want c", *got)
	}

	for _, k := range []string{"esc", "ctrl+c"} {
		m, got = asked(t, 40)
		cmd := send(m, "a", k, "enter")
		if *got != "" || m.mode != modeNormal || cmd != nil {
			t.Errorf("%s: got %q mode %v cmd %v, want a cancelled prompt", k, *got, m.mode, cmd)
		}
	}
}

func TestPromptPasteOutsideAPromptIsIgnored(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 40, 6)
	m.Update(tea.PasteMsg{Content: "abc"})
	if m.mode != modeNormal || m.prompt != nil {
		t.Errorf("a paste opened state: mode %v prompt %v", m.mode, m.prompt)
	}
}

func TestPromptNeverExceedsTheWidth(t *testing.T) {
	m, _ := asked(t, 20)
	for i := 0; i < 50; i++ {
		send(m, string(rune('a'+i%26)))
	}
	send(m, "漢")
	row := statusRow(m)
	if w := ansi.StringWidth(row); w > 20 {
		t.Errorf("status row is %d columns wide: %q", w, row)
	}
	if !strings.HasPrefix(row, "x: ") || !strings.HasSuffix(row, "漢") {
		t.Errorf("row = %q, want the label kept and the last rune shown", row)
	}
}
