package cli

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// These tests drive listText, the choice `tasker list` makes between the tree
// and the empty notice, straight from a board.
//
// They do not go through cli.Run because closing a task cannot yet be done
// from a test: internal/gitbug exposes Create and Snapshots and no write path
// for status, and the isolation test forbids this package from reaching
// git-bug itself to make one. Building the board directly is what lets the
// all-closed case be pinned at all; cli.Run covers the empty-repository path
// end to end in list_test.go.

const emptyNotice = "No tasks to show.\n"

func TestListTextOnEmptyBoard(t *testing.T) {
	got := listText(task.NewBoard(nil), false, render.Options{})

	if got != emptyNotice {
		t.Errorf("listText = %q, want %q", got, emptyNotice)
	}
}

// With every task closed, list hides every row. A tree of nothing is a lone
// blank line, which reads as a defect; the notice is what the empty board
// prints and it is what this must print too.
func TestListTextWhenEveryTaskIsClosed(t *testing.T) {
	board := task.NewBoard([]task.Snapshot{
		{ID: "aaaaaaaa", Title: "Design the board", Closed: true},
		{ID: "bbbbbbbb", Title: "Render the tree", Closed: true},
	})

	if got := listText(board, false, render.Options{}); got != emptyNotice {
		t.Errorf("listText(all=false) = %q, want %q", got, emptyNotice)
	}

	all := listText(board, true, render.Options{})
	for _, title := range []string{"Design the board", "Render the tree"} {
		if n := strings.Count(all, title); n != 1 {
			t.Errorf("listText(all=true): %q appears %d times, want 1\n%s", title, n, all)
		}
	}
	if n := strings.Count(all, "[x]"); n != 2 {
		t.Errorf("listText(all=true) showed %d closed markers, want 2:\n%s", n, all)
	}
}

// A closed task alongside an open one is the ordinary case: rows exist, so
// the tree is printed and the notice stays away.
func TestListTextKeepsTreeWhenAnyTaskIsOpen(t *testing.T) {
	board := task.NewBoard([]task.Snapshot{
		{ID: "aaaaaaaa", Title: "Closed one", Closed: true},
		{ID: "bbbbbbbb", Title: "Open one"},
	})

	got := listText(board, false, render.Options{})

	if strings.Contains(got, emptyBoard) {
		t.Errorf("listText printed the empty notice with an open task on the board:\n%q", got)
	}
	if !strings.Contains(got, "Open one") {
		t.Errorf("listText dropped the open task:\n%q", got)
	}
	if strings.Contains(got, "Closed one") {
		t.Errorf("listText showed a closed task without --all:\n%q", got)
	}
}

// The notice is dimmed when colour is on, like every other aside tasker
// prints, and carries no escape sequence when it is off.
func TestListTextDimsTheNoticeWithColor(t *testing.T) {
	plain := listText(task.NewBoard(nil), false, render.Options{Color: false})
	if strings.Contains(plain, "\x1b") {
		t.Errorf("notice without colour = %q, want no escape sequence", plain)
	}

	colored := listText(task.NewBoard(nil), false, render.Options{Color: true})
	if !strings.Contains(colored, "\x1b") {
		t.Errorf("notice with colour = %q, want it dimmed", colored)
	}
	if !strings.HasSuffix(colored, "\n") {
		t.Errorf("notice with colour = %q, want a trailing newline outside the styling", colored)
	}
}
