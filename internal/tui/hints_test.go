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
