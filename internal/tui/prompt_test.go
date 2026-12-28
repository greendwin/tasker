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
		send(m, "a", k)
		cmd := send(m, k)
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
	if w := ansi.StringWidth(gutterPlain + row); w > 20 {
		t.Errorf("status row is %d columns wide: %q", w, row)
	}
	if !strings.HasPrefix(row, "x: ") || !strings.HasSuffix(row, "漢") {
		t.Errorf("row = %q, want the label kept and the last rune shown", row)
	}
}

func TestPromptEscKeepsChangedText(t *testing.T) {
	for _, k := range []string{"esc", "ctrl+c"} {
		m, got := asked(t, 40)
		send(m, "a", k)
		if m.mode != modePrompt || m.msg != discardHint {
			t.Errorf("%s: mode %v msg %q, want an armed prompt", k, m.mode, m.msg)
		}
		send(m, k)
		if m.mode != modeNormal || *got != "" {
			t.Errorf("%s twice: mode %v submitted %q", k, m.mode, *got)
		}
	}
}

func TestPromptEscAfterTypingArmsAgain(t *testing.T) {
	m, got := asked(t, 40)
	send(m, "a", "esc", "b", "esc")
	if m.mode != modePrompt {
		t.Fatalf("mode %v, want the prompt kept", m.mode)
	}
	send(m, "enter")
	if *got != "ab" {
		t.Errorf("submitted %q, want ab", *got)
	}

	m, _ = asked(t, 40)
	send(m, "a", "esc")
	m.Update(tea.PasteMsg{Content: "z"})
	send(m, "esc")
	if m.mode != modePrompt {
		t.Errorf("a paste left the discard pending: mode %v", m.mode)
	}
}

func TestPromptUnchangedClosesOnFirstEsc(t *testing.T) {
	m, _ := asked(t, 40)
	send(m, "esc")
	if m.mode != modeNormal {
		t.Errorf("untouched prompt: mode %v", m.mode)
	}
	m, _ = asked(t, 40)
	send(m, "a", "backspace", "esc")
	if m.mode != modeNormal {
		t.Errorf("text restored: mode %v", m.mode)
	}

	src := source(standardBoard(t))
	m = sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAD7, "")
	send(m, "L")
	if m.mode != modePrompt {
		t.Fatalf("L: mode %v", m.mode)
	}
	send(m, "esc")
	if m.mode != modeNormal {
		t.Errorf("prefilled prompt left as is: mode %v", m.mode)
	}
}

func TestPromptPasteClearsTheDiscardHint(t *testing.T) {
	m, got := asked(t, 40)
	send(m, "a", "esc")
	m.Update(tea.PasteMsg{Content: "b"})
	if m.msg != "" {
		t.Errorf("msg = %q, want the hint cleared", m.msg)
	}
	send(m, "enter")
	if *got != "ab" {
		t.Errorf("submitted %q, want ab", *got)
	}
}
