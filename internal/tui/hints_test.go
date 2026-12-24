package tui

import (
	"strings"
	"testing"
)

const (
	taskHintsWant   = "s r R d x status  c C new  enter e E edit  space mark  m move  J K order  a closed  l h fold  t todo  L labels  n note  # cat  tab detail  A all  q quit"
	headerHintsWant = "l h fold  enter e rename  J K order  a closed  c new story  N new category  A all  q quit"
)

func TestHintsOnTaskRow(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	if got := statusLine(m); !strings.HasPrefix(got, taskHintsWant) {
		t.Errorf("status bar = %q", got)
	}
}

func TestHintsOnHeaderRow(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, "", "legacy:backend")
	if got := statusLine(m); !strings.HasPrefix(got, headerHintsWant) {
		t.Errorf("status bar = %q", got)
	}
}

func TestBadgeWithMarks(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	send(m, "space", "space")
	if got := statusLine(m); !strings.HasPrefix(got, "[2 MARKED]  esc clear  s r R d") {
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

func TestNoBadgeInNormalMode(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	if got := statusLine(m); strings.HasPrefix(got, "[") {
		t.Errorf("status bar = %q", got)
	}
}

func TestBadgeForModes(t *testing.T) {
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
	m := sized(New(source(standardBoard(t)), Options{}), 30, 12)
	send(m, "space", "space")
	if got := statusLine(m); !strings.HasPrefix(got, "[2 MARKED]  esc clear  ") {
		t.Errorf("narrow bar = %q", got)
	}
}

func TestHintsOnEmptyTree(t *testing.T) {
	m := sized(New(source(board(t)), Options{}), 200, 12)
	if got := statusLine(m); !strings.HasPrefix(got, "c new story  N new category  q quit") {
		t.Errorf("status bar = %q", got)
	}
}

func TestHeaderHintsWithoutRenameOnUncategorized(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 200, 12)
	cursorTo(t, m, "", "")
	if strings.Contains(statusLine(m), "e rename") {
		t.Errorf("status %q offers rename on (uncategorized)", statusLine(m))
	}
}
