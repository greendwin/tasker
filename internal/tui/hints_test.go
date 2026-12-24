package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/task"
)

func TestHintsOnTaskRow(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, idAE2, "")
	want := "s start  r review  d done  enter edit  c new  space mark  m move  ? keys"
	if got := statusLine(m); !strings.HasPrefix(got, want) {
		t.Errorf("status bar = %q", got)
	}
}

func TestHintsSayBack(t *testing.T) {
	t.Parallel()
	src := source(board(t, taskSpec{id: idAB1, alias: "ab1", title: "T", ord: "a", status: task.StatusInProgress, prev: task.StatusInReview}))
	m := sized(New(src, Options{}), 200, 12)
	if got := statusLine(m); !strings.HasPrefix(got, "s back to review  ") {
		t.Errorf("status bar = %q", got)
	}
}

func TestHintsSkipANoOpToggle(t *testing.T) {
	t.Parallel()
	// A done task whose previous status is done too: d would toggle to done.
	src := source(board(t, taskSpec{id: idAB1, alias: "ab1", title: "T", ord: "a", status: task.StatusDone, prev: task.StatusDone}))
	m := sized(New(src, Options{}), 200, 12)
	if got := statusLine(m); strings.Contains(got, "d done") || strings.Contains(got, "back to done") {
		t.Errorf("status bar = %q offers a no-op", got)
	}
}

func TestHintsOnHeaderRow(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, "", "legacy:backend")
	want := "enter rename  h fold  c new story  N new category  J K order  ? keys"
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
	if got := statusLine(m); !strings.HasPrefix(got, "[2 MARKED]  esc clear  s start  r review  d done  x cancel  R reset  m move  # cat  ? keys") {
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
	full := strings.Split(strings.TrimSuffix(m.hintText(200), "  "+keysHint), "  ")
	for w := 10; w <= 80; w++ {
		got := m.hintText(w)
		if !strings.HasSuffix(got, keysHint) || len(got) > w {
			t.Fatalf("w=%d: %q", w, got)
		}
		rest := strings.TrimSuffix(strings.TrimSuffix(got, keysHint), "  ")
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
	m := sized(New(source(standardBoard(t)), Options{}), 30, 12)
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

// On (uncategorized) J and K refuse, while c makes an uncategorised story.
func TestHintsOnUncategorizedHeaderSkipOrder(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, "", "")
	if got := statusLine(m); !strings.HasPrefix(got, "h fold  c new story  N new category  ? keys") {
		t.Errorf("status bar = %q", got)
	}
}

// On the needs-a-newer-tasker header c, J and K refuse like enter.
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
	if got := statusLine(m); !strings.HasPrefix(got, "[2 MARKED]  esc clear  ? keys") {
		t.Errorf("status bar = %q", got)
	}
}

// No hinted key refuses: on every line of boards with stubs and virtual
// groups, with and without marks, each key the bar offers is pressed on a
// fresh model and must not answer with a refusal.
func TestHintedKeysNeverRefuse(t *testing.T) {
	t.Parallel()
	boards := map[string]func(*testing.T) *task.Board{
		"standard": standardBoard, "newer": newerBoard, "filed": filedBoard, "under stub": underStubBoard,
	}
	refusal := func(m *Model) bool {
		return m.msgWarn && (strings.Contains(m.msg, "not a category") || strings.Contains(m.msg, "needs a newer tasker"))
	}
	for name, mk := range boards {
		for _, markStub := range []bool{false, true} {
			setup := func() *Model {
				m := sized(New(source(mk(t)), Options{}), 200, 40)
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
				for _, e := range m.hintEntries() {
					var keys []string
					for _, b := range keyTable() {
						if b.hint != nil && strings.HasPrefix(e, b.show+" ") {
							keys = b.keys
						}
					}
					if keys == nil {
						t.Fatalf("no binding for hint %q", e)
					}
					for _, k := range keys {
						f := setup()
						f.moveTo(i)
						send(f, k)
						if refusal(f) {
							t.Errorf("%s marks=%t line %d: hinted %q refuses: %q", name, markStub, i, e, f.msg)
						}
					}
				}
			}
		}
	}
}
