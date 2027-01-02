package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

func TestHintsOnTaskRow(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, idAE2, "")
	want := "s start  d done  enter edit  c new  space mark  m move  ? keys"
	if got := statusLine(m); !strings.HasPrefix(got, want) {
		t.Errorf("status bar = %q", got)
	}
}

func TestHintsSayReset(t *testing.T) {
	t.Parallel()
	bar := func(s task.Status) string {
		src := source(board(t, taskSpec{id: idAB1, alias: "ab1", title: "T", ord: "a", status: s}))
		m := sized(New(src, Options{}), 200, 12)
		send(m, "A")
		cursorTo(t, m, idAB1, "")
		return statusLine(m)
	}
	if got := bar(task.StatusInProgress); !strings.HasPrefix(got, "[ALL]  s reset  ") || strings.Contains(got, "back to") {
		t.Errorf("in progress: status bar = %q", got)
	}
	if got := bar(task.StatusDone); !strings.Contains(got, "d reset") || strings.Contains(got, "d done") || strings.Contains(got, "back to") {
		t.Errorf("done: status bar = %q", got)
	}
}

func TestHintsOnHeaderRow(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, "", "legacy:backend")
	want := "enter rename  h fold  c new story  N new category  m move  ? keys"
	if got := statusLine(m); !strings.HasPrefix(got, want) {
		t.Errorf("status bar = %q", got)
	}
	send(m, "h")
	if got := statusLine(m); !strings.HasPrefix(got, "enter rename  l unfold  c new story") {
		t.Errorf("folded status bar = %q", got)
	}
}

func TestHintsOnUncategorizedHeader(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, "", "")
	if got := statusLine(m); strings.Contains(got, "enter rename") || !strings.HasPrefix(got, "h fold  c new story") {
		t.Errorf("status %q on (uncategorized)", got)
	}
}

func TestHintsOnEmptyTree(t *testing.T) {
	t.Parallel()
	m := sized(New(source(board(t)), Options{}), 200, 12)
	if got := statusLine(m); !strings.HasPrefix(got, "c new story  N new category  ? keys") {
		t.Errorf("status bar = %q", got)
	}
}

func TestBadgeWithMarks(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	send(m, "space", "space")
	if got := statusLine(m); !strings.HasPrefix(got, "[2 MARKED]  esc clear  s start  S review  d done  x cancel  R reset  m move  # cat  y copy refs  ? keys") {
		t.Errorf("status bar = %q", got)
	}
	c := sized(New(source(standardBoard(t)), Options{Color: true}), 200, 12)
	send(c, "space", "space")
	rows := strings.Split(c.screen(), "\n")
	bar := rows[len(rows)-1]
	if i, j := strings.Index(bar, reverseOn), strings.Index(bar, "2 MARKED"); i < 0 || j < i {
		t.Errorf("coloured bar = %q, want reverse video before the badge", bar)
	}
}

func TestHintsDropWholeEntriesWhenNarrow(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, idAE2, "")
	keys := hintLine(render.NewStyles(false), []hint{keysHint})
	full := strings.Split(strings.TrimSuffix(m.hintText(200), "  "+keys), "  ")
	for w := 10; w <= 80; w++ {
		got := m.hintText(w)
		if !strings.HasSuffix(got, keys) || len(got) > w {
			t.Fatalf("w=%d: %q", w, got)
		}
		rest := strings.TrimSuffix(strings.TrimSuffix(got, keys), "  ")
		if rest == "" {
			continue
		}
		parts := strings.Split(rest, "  ")
		for i, p := range parts {
			if p != full[i] {
				t.Fatalf("w=%d: entry %q is not %q in %q", w, p, full[i], got)
			}
		}
	}
}

func TestHintsNarrowerThanKeysHint(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 4, 12)
	if got := statusLine(m); ansi.StringWidth(got) > 4 {
		t.Errorf("status bar = %q wider than the window", got)
	}
}

func TestNoBadgeInNormalMode(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	if got := statusLine(m); strings.HasPrefix(got, "[") {
		t.Errorf("status bar = %q", got)
	}
}

// With closed tasks shown by A the tree looks like any other, so the bar says it.
func TestBadgeWhileAllAreShown(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	for _, step := range []struct {
		keys []string
		want string
	}{
		{[]string{"A"}, "[ALL]  "},
		{[]string{"space"}, "[ALL · 1 MARKED]"},
		{[]string{"f2"}, "[ALL · ACTIVE"},
		{[]string{"esc", "esc"}, "[ALL]  "},
	} {
		send(m, step.keys...)
		if got := statusLine(m); !strings.HasPrefix(got, step.want) {
			t.Errorf("after %v: status bar = %q, want %q first", step.keys, got, step.want)
		}
	}
	send(m, "A")
	if got := statusLine(m); strings.HasPrefix(got, "[") {
		t.Errorf("A again: status bar = %q, want no badge", got)
	}
}

func TestBadgeForModes(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	m.mode = modeMove
	if got := statusLine(m); !strings.HasPrefix(got, "[MOVE]  j k place  h l level  enter move  esc cancel  q quit") {
		t.Errorf("move bar = %q", got)
	}
	m.mode = modeEdit
	if got := statusLine(m); !strings.HasPrefix(got, "[EDIT]  enter save  esc cancel  ctrl+e editor") {
		t.Errorf("edit bar = %q", got)
	}
}

func TestBadgeSurvivesANarrowBar(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 32, 12)
	send(m, "space", "space")
	if got := statusLine(m); !strings.HasPrefix(got, "[2 MARKED]  esc clear  ") {
		t.Errorf("narrow bar = %q", got)
	}
}

// A stub row refuses every writing key, so the bar hints only what acts.
func TestHintsOnStubRow(t *testing.T) {
	t.Parallel()
	m := sized(New(source(newerBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, idNewer, "")
	if got := statusLine(m); !strings.HasPrefix(got, "space mark  ? keys") {
		t.Errorf("status bar = %q", got)
	}
}

// On (uncategorized) m refuses, while c makes an uncategorised story.
func TestHintsOnUncategorizedHeaderSkipMove(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, "", "")
	if got := statusLine(m); !strings.HasPrefix(got, "h fold  c new story  N new category  ? keys") {
		t.Errorf("status bar = %q", got)
	}
}

// On the needs-a-newer-tasker header c and m refuse like enter.
func TestHintsOnUnreadableHeader(t *testing.T) {
	t.Parallel()
	m := sized(New(source(newerBoard(t)), Options{}), 200, 20)
	cursorTo(t, m, "", task.UnreadableGroup)
	if got := statusLine(m); !strings.HasPrefix(got, "h fold  N new category  ? keys") {
		t.Errorf("status bar = %q", got)
	}
}

// underStubBoard is the standard stories plus stub N1 and its readable child.
func underStubBoard(t *testing.T) *task.Board {
	t.Helper()
	var snaps []task.Snapshot
	for _, s := range standardSpecs() {
		snaps = append(snaps, task.Snapshot{ID: s.id, Title: s.title,
			Labels: []string{task.AliasPrefix + s.alias, task.OrdPrefix + s.ord}})
	}
	snaps = append(snaps, task.Snapshot{ID: idChildOfStub, Title: "child",
		Labels: []string{task.AliasPrefix + "c1", task.OrdPrefix + "m", task.ParentPrefix + idNewer}})
	b := task.NewBoardWith(snaps, []task.Unreadable{{ID: idNewer, Newer: true}})
	if len(b.Repairs) != 0 {
		t.Fatalf("fixture board needed repairs: %v", b.Repairs)
	}
	return b
}

const idChildOfStub = "7ch0000000000000000000000000000000000ch0"

// c beside a task under a stub, or a story filed under one, is refused.
func TestHintsSkipCreateBesideAStub(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		b  func(*testing.T) *task.Board
		id string
	}{
		"parent is a stub":   {underStubBoard, idChildOfStub},
		"category is a stub": {filedBoard, idAF9[:36] + "f001"},
	} {
		m := sized(New(source(c.b(t)), Options{}), 200, 30)
		cursorTo(t, m, c.id, "")
		if got := statusLine(m); strings.Contains(got, "c new") {
			t.Errorf("%s: status bar = %q offers c", name, got)
		}
	}
}

// Marks holding a stub refuse every batch key; only esc still acts.
func TestHintsWithAMarkedStub(t *testing.T) {
	t.Parallel()
	m := sized(New(source(newerBoard(t)), Options{}), 200, 20)
	cursorTo(t, m, idAB1, "")
	send(m, "space")
	cursorTo(t, m, idNewer, "")
	send(m, "space")
	cursorTo(t, m, idAB1, "")
	if got := statusLine(m); !strings.HasPrefix(got, "[2 MARKED]  esc clear  y copy refs  ? keys") {
		t.Errorf("status bar = %q", got)
	}
}

// A sync does not write to the row, so F5 is hinted on a stub as well.
func TestSyncIsHintedOnAStub(t *testing.T) {
	t.Parallel()
	m := sized(New(source(newerBoard(t)), Options{}), 200, 20)
	m.opts.Sync = func() SyncResult { return SyncResult{} }
	m.sync.unsynced = 3
	cursorTo(t, m, idNewer, "")
	if got := statusLine(m); !strings.Contains(got, "F5 sync") {
		t.Errorf("status bar = %q, want F5 sync", got)
	}
}

// No hinted key refuses: on every line of boards with stubs and virtual
// groups, with and without marks, each key the bar offers is pressed on a
// fresh model and must not answer with a refusal.
func TestHintedKeysNeverRefuse(t *testing.T) {
	t.Parallel()
	hintedKeysNeverRefuse(t, false)
}

// The same for the hints Shift shows, each key pressed with Shift held.
func TestShiftHintsNeverRefuse(t *testing.T) {
	t.Parallel()
	hintedKeysNeverRefuse(t, true)
}

func hintedKeysNeverRefuse(t *testing.T, shift bool) {
	t.Helper()
	boards := map[string]func(*testing.T) *task.Board{
		"standard": standardBoard, "newer": newerBoard, "filed": filedBoard, "under stub": underStubBoard,
		"damaged": func(t *testing.T) *task.Board { return stubBoard(t, task.Unreadable{ID: idBad}) },
	}
	refusal := func(m *Model) bool { return m.msgWarn }
	for name, mk := range boards {
		for _, markStub := range []bool{false, true} {
			setup := func() *Model {
				m := sized(editorModel(t, source(mk(t)), &fakeEditor{}), 200, 40)
				if markStub {
					for i, l := range m.lines {
						if tk := m.src.Board().Tasks[l.TaskID]; tk != nil && tk.Unreadable != nil {
							m.moveTo(i)
							send(m, "space")
							break
						}
					}
				}
				return m
			}
			n := len(setup().lines)
			for i := 0; i < n; i++ {
				m := setup()
				m.moveTo(i)
				if shift {
					shiftDown(m)
				}
				for _, e := range m.hintEntries() {
					var keys []string
					for _, b := range keyTable() {
						if (b.hint != nil || b.shiftHint != nil) && e.key == b.show {
							keys = b.keys
						}
					}
					if keys == nil {
						t.Fatalf("no binding for hint %q", e)
					}
					for _, k := range keys {
						f := setup()
						f.moveTo(i)
						if shift {
							shiftDown(f)
							if cmd := sendShifted(f, k); cmd != nil && f.mode != modeConfirm {
								f.Update(cmd())
							}
						} else {
							send(f, k)
						}
						if refusal(f) {
							t.Errorf("%s marks=%t line %d: hinted %q refuses: %q", name, markStub, i, e, f.msg)
						}
					}
				}
			}
		}
	}
}

// With colour on every key of the status bar is in the Command style and
// its word is plain, in every mode.
func TestStatusBarKeysInColour(t *testing.T) {
	t.Parallel()
	st := render.NewStyles(true)
	for name, c := range map[string]struct {
		setup func(m *Model)
		pairs [][2]string
	}{
		"task row": {func(m *Model) { cursorTo(t, m, idAE2, "") },
			[][2]string{{"s", "start"}, {"enter", "edit"}, {"space", "mark"}, {"?", "keys"}}},
		"header": {func(m *Model) { cursorTo(t, m, "", "legacy:backend") },
			[][2]string{{"enter", "rename"}, {"m", "move"}, {"?", "keys"}}},
		"marks": {func(m *Model) { send(m, "space") },
			[][2]string{{"esc", "clear"}, {"#", "cat"}, {"?", "keys"}}},
		"edit": {func(m *Model) { cursorTo(t, m, idAE2, ""); send(m, "e") },
			[][2]string{{"enter", "save"}, {"esc", "cancel"}, {"ctrl+e", "editor"}}},
		"create": {func(m *Model) { cursorTo(t, m, idAE2, ""); send(m, "c") },
			[][2]string{{"enter", "create"}, {"esc", "cancel"}, {"ctrl+e", "editor"}}},
		"gone edit": {func(m *Model) { cursorTo(t, m, idAE2, ""); send(m, "e"); m.edit.gone = true },
			[][2]string{{"enter esc", "close"}}},
		"move": {func(m *Model) { cursorTo(t, m, idAE2, ""); send(m, "m") },
			[][2]string{{"j k", "place"}, {"h l", "level"}, {"enter", "move"}, {"esc", "cancel"}, {"q", "quit"}}},
		"keys": {func(m *Model) { send(m, "?") },
			[][2]string{{"esc ? q", "close"}}},
	} {
		m := sized(New(source(standardBoard(t)), Options{Color: true}), 200, 12)
		c.setup(m)
		rows := strings.Split(m.screen(), "\n")
		bar := rows[len(rows)-1]
		for _, p := range c.pairs {
			key, word := p[0], p[1]
			if want := st.Command(key) + " " + word; !strings.Contains(bar, want) {
				t.Errorf("%s: bar %q lacks %q", name, bar, want)
			}
		}
	}
}

// With colour off the bar of every fixed mode reads as before.
func TestFixedHintsPlain(t *testing.T) {
	t.Parallel()
	st := render.NewStyles(false)
	for got, want := range map[string]string{
		hintLine(st, editHints):     "enter save  esc cancel  ctrl+e editor",
		hintLine(st, createHints):   "enter create  esc cancel  ctrl+e editor",
		hintLine(st, goneEditHints): "enter esc close",
		hintLine(st, moveHints):     "j k place  h l level  enter move  esc cancel  q quit",
		hintLine(st, keysHints):     "esc ? q close",
	} {
		if got != want {
			t.Errorf("hints %q, want %q", got, want)
		}
	}
}

// The key window opened over marks keeps the gap between badge and hints.
func TestKeyWindowBarWithMarks(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 30)
	send(m, "space", "?")
	if got := statusLine(m); !strings.HasPrefix(got, "[1 MARKED]  esc ? q close") {
		t.Errorf("status bar = %q", got)
	}
}

// TestNarrowBarDropsHintsButKeepsTheRightSide: a width where the hints lose
// whole entries to make room for a message, which is shown whole.
func TestNarrowBarDropsHintsButKeepsTheRightSide(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, idAE2, "")
	const msg = "start: ok"
	m.msg = msg
	keys := hintLine(render.NewStyles(false), []hint{keysHint})
	full := strings.Split(strings.TrimSuffix(m.hintText(200), "  "+keys), "  ")
	const w = 50
	m.width = w
	bar := ansi.Strip(m.statusBar())
	if got := ansi.StringWidth(bar); got != w {
		t.Fatalf("bar width = %d, want %d: %q", got, w, bar)
	}
	if !strings.HasSuffix(bar, msg) || strings.Contains(bar, "…") {
		t.Fatalf("right side cut: %q", bar)
	}
	left := strings.TrimSpace(strings.TrimSuffix(bar, msg))
	if !strings.HasSuffix(left, keys) {
		t.Fatalf("keys hint lost: %q", bar)
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimSuffix(left, keys), "  "), "  ")
	if len(parts) == 0 || len(parts) >= len(full) {
		t.Fatalf("hints kept %d of %d entries: %q", len(parts), len(full), bar)
	}
	for i, p := range parts {
		if p != full[i] {
			t.Errorf("entry %q is not %q in %q", p, full[i], bar)
		}
	}
}

// o0: what stands on the left of the status bar starts where the category
// headers do, in every mode.
func TestStatusBarAlignsWithTheHeaders(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		keys []string
		want string
	}{
		"hints":  {nil, "s start"},
		"badge":  {[]string{"space"}, "[1 MARKED]"},
		"move":   {[]string{"m"}, "[MOVE]"},
		"edit":   {[]string{"enter"}, "[EDIT]"},
		"filter": {[]string{"/"}, "[FILTER]"},
		"keys":   {[]string{"?"}, "esc ? q close"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := sized(New(source(standardBoard(t)), Options{}), 80, 30)
			cursorTo(t, m, idAE2, "")
			top := plainScreen(m)[0]
			header := len(top) - len(strings.TrimLeft(top, " "))
			send(m, tt.keys...)
			s := plainScreen(m)
			if got := s[len(s)-1]; header != 2 || strings.Index(got, tt.want) != header {
				t.Errorf("status bar %q, want %q in column %d", got, tt.want, header)
			}
		})
	}
	t.Run("question", func(t *testing.T) {
		t.Parallel()
		m := sized(New(source(standardBoard(t)), Options{}), 80, 30)
		send(m, "x")
		s := plainScreen(m)
		if got := s[len(s)-1]; !strings.HasPrefix(got, "  [CANCEL]") {
			t.Errorf("status bar %q", got)
		}
	})
	t.Run("narrow", func(t *testing.T) {
		t.Parallel()
		for w := 1; w < 60; w++ {
			for _, keys := range [][]string{nil, {"space"}, {"m"}, {"/"}} {
				m := sized(New(source(standardBoard(t)), Options{}), w, 10)
				cursorTo(t, m, idAE2, "")
				send(m, keys...)
				s := plainScreen(m)
				if got := s[len(s)-1]; ansi.StringWidth(got) > w {
					t.Errorf("status bar %q is wider than %d", got, w)
				}
			}
		}
	})
}
