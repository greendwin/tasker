package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/task"
)

// wantCopied runs cmd and checks what it has the terminal copy.
func wantCopied(t *testing.T, cmd tea.Cmd, want string) {
	t.Helper()
	if cmd == nil {
		t.Fatalf("nothing copied, want %q", want)
	}
	if got := cmd(); got != tea.SetClipboard(want)() {
		t.Errorf("copied %q, want %q", got, want)
	}
}

func TestYankCopiesTheRefUnderTheCursor(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 120, 12)
	cursorTo(t, m, idAE2, "")
	wantCopied(t, send(m, "y"), "ae2/4ae2000")
	if got := statusLine(m); !strings.HasSuffix(got, "  copied ae2/4ae2000") {
		t.Errorf("status bar = %q", got)
	}
}

func TestYankCopiesTheMarkedRefsInTreeOrder(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 120, 12)
	for _, id := range []string{idCJ5, idAB1} {
		cursorTo(t, m, id, "")
		send(m, "space")
	}
	if got := statusLine(m); !strings.Contains(got, "y copy refs") {
		t.Errorf("status bar = %q", got)
	}
	var want []string
	for _, l := range m.lines {
		switch l.TaskID {
		case idCJ5:
			want = append(want, "cj5/6cj5000")
		case idAB1:
			want = append(want, "ab1/1ab1000")
		}
	}
	send(m, "home") // a header: the marks count, not the cursor
	wantCopied(t, send(m, "y"), strings.Join(want, " "))
	if len(m.marked) > 0 {
		t.Errorf("still marked: %v", m.marked)
	}
	if got := statusLine(m); !strings.HasSuffix(got, "  copied 2 refs") {
		t.Errorf("status bar = %q", got)
	}
}

func TestYankOnAHeaderDoesNothing(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 120, 12)
	send(m, "home")
	if cmd := send(m, "y"); cmd != nil || m.msg != "" {
		t.Errorf("command %v, message %q", cmd, m.msg)
	}
}

func TestYankCopiesTheRefOfAnUnreadableTask(t *testing.T) {
	t.Parallel()
	m := sized(New(source(stubBoard(t, task.Unreadable{ID: idBad})), Options{}), 120, 14)
	cursorTo(t, m, idBad, "")
	wantCopied(t, send(m, "y"), idBad[:7])
}
