package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/task"
)

func TestShiftHints(t *testing.T) {
	t.Parallel()
	on := func(id, cat string) func(*testing.T, *Model) {
		return func(t *testing.T, m *Model) { cursorTo(t, m, id, cat) }
	}
	mark := func(ids ...string) func(*testing.T, *Model) {
		return func(t *testing.T, m *Model) {
			for _, id := range ids {
				cursorTo(t, m, id, "")
				send(m, "space")
			}
		}
	}
	empty := func(t *testing.T) *task.Board { return board(t) }
	inReview := func(t *testing.T) *task.Board {
		return board(t, taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a", status: task.StatusInReview})
	}
	for name, c := range map[string]struct {
		b    func(*testing.T) *task.Board
		at   func(*testing.T, *Model)
		want string
	}{
		"in progress":      {standardBoard, on(idAB1, ""), "C new subtask  E editor  L labels  M move under  J K order  S review  R reset  A show closed  ? keys"},
		"pending":          {standardBoard, on(idAE2, ""), "C new subtask  E editor  L labels  M move under  J K order  S review  A show closed  ? keys"},
		"in review":        {inReview, on(idAB1, ""), "C new subtask  E editor  L labels  M move under  J K order  S reset  R reset  A show closed  ? keys"},
		"header":           {standardBoard, on("", "legacy:backend"), "N new category  J K order  A show closed  ? keys"},
		"uncategorized":    {standardBoard, on("", ""), "N new category  A show closed  ? keys"},
		"empty tree":       {empty, func(*testing.T, *Model) {}, "N new category  A show closed  ? keys"},
		"marked siblings":  {standardBoard, mark(idAD7, idAE2), "[2 MARKED]  L labels  M move under  J K order  S review  R reset  ? keys"},
		"marked strangers": {standardBoard, mark(idAD7, idCJ5), "[2 MARKED]  L labels  M move under  S review  R reset  ? keys"},
		"stub":             {newerBoard, on(idNewer, ""), "A show closed  ? keys"},
		"closed shown": {standardBoard, func(t *testing.T, m *Model) {
			send(m, "A")
			cursorTo(t, m, idAB1, "")
		}, "[ALL]  C new subtask  E editor  L labels  M move under  J K order  S review  R reset  A hide closed  ? keys"},
	} {
		m := sized(New(source(c.b(t)), Options{}), 200, 30)
		c.at(t, m)
		shiftDown(m)
		if got := statusLine(m); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: status bar = %q, want %q", name, got, c.want)
		}
	}
}

func TestShiftHintsDropWholeEntriesWhenNarrow(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 40, 20)
	cursorTo(t, m, idAB1, "")
	shiftDown(m)
	if got, want := statusRow(m), "C new subtask  E editor  ? keys"; got != want {
		t.Errorf("status bar = %q, want %q", got, want)
	}
}

func TestShiftLeavesTheUsualBar(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 20)
	before := statusLine(m)
	shiftDown(m)
	if statusLine(m) == before {
		t.Fatal("Shift did not change the bar")
	}
	shiftUp(m)
	if got := statusLine(m); got != before {
		t.Errorf("status bar = %q, want %q", got, before)
	}
}

func TestViewAsksForShiftInNormalModeOnly(t *testing.T) {
	t.Parallel()
	all := tea.KeyboardEnhancements{ReportEventTypes: true, ReportAllKeysAsEscapeCodes: true, ReportAssociatedText: true}
	for name, c := range map[string]struct {
		id   string
		key  string
		mode mode
		want tea.KeyboardEnhancements
	}{
		"normal":     {idAB1, "", modeNormal, all},
		"key window": {idAB1, "?", modeKeys, tea.KeyboardEnhancements{}},
		"confirm":    {idAE2, "x", modeConfirm, tea.KeyboardEnhancements{}}, // ae2 has an open subtask
		"move":       {idAB1, "m", modeMove, tea.KeyboardEnhancements{}},
		"prompt":     {idAB1, "L", modePrompt, tea.KeyboardEnhancements{}},
		"title edit": {idAB1, "e", modeEdit, tea.KeyboardEnhancements{}},
		"create row": {idAB1, "c", modeEdit, tea.KeyboardEnhancements{}},
	} {
		m := sized(New(source(standardBoard(t)), Options{}), 80, 20)
		cursorTo(t, m, c.id, "")
		if c.key != "" {
			send(m, c.key)
		}
		if m.mode != c.mode {
			t.Fatalf("%s: mode = %v, want %v", name, m.mode, c.mode)
		}
		if got := m.View().KeyboardEnhancements; got != c.want {
			t.Errorf("%s: KeyboardEnhancements = %+v, want %+v", name, got, c.want)
		}
	}
}

// A terminal that reports every key but no text would type "a" for Shift+A, so
// the TUI stops asking it for the reports, for good.
func TestViewStopsAskingATerminalWithoutText(t *testing.T) {
	t.Parallel()
	const allKeys, text = ansi.KittyReportAllKeysAsEscapeCodes, ansi.KittyReportAssociatedKeys
	for name, c := range map[string]struct {
		flags []int
		asks  bool
	}{
		"every key without text":            {flags: []int{allKeys}},
		"later without either":              {flags: []int{allKeys, ansi.KittyDisambiguateEscapeCodes}},
		"every key with text":               {flags: []int{allKeys | text}, asks: true},
		"neither, as outside normal mode":   {flags: []int{ansi.KittyDisambiguateEscapeCodes}, asks: true},
		"no answer, as in most terminals":   {asks: true},
		"with text, then outside, and back": {flags: []int{allKeys | text, 0, allKeys | text}, asks: true},
	} {
		m := sized(New(source(standardBoard(t)), Options{}), 80, 20)
		for _, f := range c.flags {
			m.Update(tea.KeyboardEnhancementsMsg{Flags: f})
		}
		if got := m.View().KeyboardEnhancements != (tea.KeyboardEnhancements{}); got != c.asks {
			t.Errorf("%s: asks = %t, want %t", name, got, c.asks)
		}
	}
}

func TestShiftHintsNeverStick(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		do    func(t *testing.T, m *Model)
		stays bool
	}{
		"right Shift released": {do: func(_ *testing.T, m *Model) { m.Update(tea.KeyReleaseMsg{Code: tea.KeyRightShift}) }},
		"a key without Shift":  {do: func(_ *testing.T, m *Model) { send(m, "j") }},
		"through a prompt": {do: func(t *testing.T, m *Model) {
			sendShifted(m, "M")
			if m.mode != modePrompt || m.shift {
				t.Fatalf("after M: mode = %v, shift = %t, want an open prompt without shift", m.mode, m.shift)
			}
			send(m, "esc")
		}},
		"through the editor": {do: func(t *testing.T, m *Model) { edited(t, m, sendShifted(m, "E")) }},
		"a shifted key":      {do: func(_ *testing.T, m *Model) { sendShifted(m, "J") }, stays: true},
	} {
		m := sized(editorModel(t, source(standardBoard(t)), &fakeEditor{}), 200, 20)
		cursorTo(t, m, idAD7, "")
		shiftDown(m)
		if !strings.HasPrefix(statusLine(m), "C new subtask") {
			t.Fatalf("%s: no Shift hints: %q", name, statusLine(m))
		}
		c.do(t, m)
		if m.mode != modeNormal {
			t.Fatalf("%s: mode = %v", name, m.mode)
		}
		if got := strings.HasPrefix(statusLine(m), "C new subtask"); got != c.stays {
			t.Errorf("%s: Shift hints shown = %t: %q", name, got, statusLine(m))
		}
	}
}

func TestBareModifiersAreNotKeys(t *testing.T) {
	t.Parallel()
	for name, code := range map[string]rune{
		"Shift": tea.KeyLeftShift, "Ctrl": tea.KeyLeftCtrl, "Alt": tea.KeyRightAlt, "Caps Lock": tea.KeyCapsLock,
	} {
		m := sized(New(source(standardBoard(t)), Options{}), 80, 20)
		m.setStatus("kept", true)
		m.Update(tea.KeyPressMsg{Code: code})
		if m.msg != "kept" {
			t.Errorf("%s alone left the message %q", name, m.msg)
		}
	}

	m := sized(New(source(standardBoard(t)), Options{}), 80, 20)
	cursorTo(t, m, idAB1, "")
	send(m, "L", "x", "esc")
	if !m.prompt.armed {
		t.Fatal("esc over typed text did not arm the discard")
	}
	shiftDown(m)
	if got := m.prompt.line.String(); got != "x" || !m.prompt.armed || m.msg != discardHint {
		t.Errorf("Shift in a prompt: text %q, armed %t, message %q", got, m.prompt.armed, m.msg)
	}
}

func TestShiftSpaceMarks(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 20)
	cursorTo(t, m, idAD7, "")
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " ", Mod: tea.ModShift})
	if !m.marked[idAD7] || m.cursorLine().TaskID != idAE2 {
		t.Errorf("marked = %v, cursor on %q", m.marked, m.cursorLine().TaskID)
	}
}

func TestReleaseIsNotAPress(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, idAD7, "")
	m.setStatus("kept", true)
	m.Update(tea.KeyReleaseMsg{Code: 'd', Text: "d"})
	wantCalls(t, src)
	if m.msg != "kept" {
		t.Errorf("a release left the message %q", m.msg)
	}
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j", IsRepeat: true})
	if got := m.cursorLine().TaskID; got != idAE2 {
		t.Errorf("a repeated j left the cursor on %q", got)
	}
}
