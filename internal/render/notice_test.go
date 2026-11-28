package render_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

func TestHeadlineNamesTheTaskAndTheVerb(t *testing.T) {
	b := fixtureBoard(t)

	if got, want := render.Headline(mustResolve(t, b, "ab1"), "created", render.Options{}),
		"Task ab1 created\n"; got != want {
		t.Errorf("Headline = %q, want %q", got, want)
	}
}

// TestHeadlineOfATaskWithoutAnAlias pins that the headline names a task the
// same way a row does: by its id prefix when reclamation left it without an
// alias.
func TestHeadlineOfATaskWithoutAnAlias(t *testing.T) {
	const orphan = "1f3c9ab0000000000000000000000000000000ff"
	b := board(t, taskSpec{id: orphan, title: "Lost alias", status: task.StatusPending})

	if got, want := render.Headline(mustResolve(t, b, orphan), "added", render.Options{}),
		"Task 1f3c9ab added\n"; got != want {
		t.Errorf("Headline = %q, want %q", got, want)
	}
}

// TestHeadlineColorsTheLineGreenAndTheRefBlue pins the mockup's palette for
// the one line every mutating command opens with.
func TestHeadlineColorsTheLineGreenAndTheRefBlue(t *testing.T) {
	b := fixtureBoard(t)
	got := render.Headline(mustResolve(t, b, "ab1"), "created", render.Options{Color: true})

	for _, want := range []string{"\x1b[32mTask", "\x1b[34mab1", "\x1b[32m created"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q not found in %q", want, got)
		}
	}
	if stripANSI(got) != "Task ab1 created\n" {
		t.Errorf("styled headline = %q, want the plain one under the escapes", got)
	}
}

// TestReclaimedNamesTheTaskThatLostTheAlias pins the notice a creation prints
// when every two-character alias was taken: the task it was taken from no
// longer has one, so it is named by its id prefix and its title.
func TestReclaimedNamesTheTaskThatLostTheAlias(t *testing.T) {
	const orphan = "1f3c9ab0000000000000000000000000000000ff"
	b := board(t, taskSpec{id: orphan, title: "Design login flow", status: task.StatusDone})

	got := render.Reclaimed("a4", mustResolve(t, b, orphan), render.Options{})
	if want := "a4 reclaimed from 1f3c9ab (Design login flow)\n"; got != want {
		t.Errorf("Reclaimed = %q, want %q", got, want)
	}
}

func TestReclaimedStripsControlCharactersFromTheTitle(t *testing.T) {
	const orphan = "1f3c9ab0000000000000000000000000000000ff"
	b := board(t, taskSpec{id: orphan, title: "Red \x1b[31malert", status: task.StatusDone})

	got := render.Reclaimed("a4", mustResolve(t, b, orphan), render.Options{})
	if strings.ContainsRune(got, '\x1b') {
		t.Errorf("control character survived rendering: %q", got)
	}
}

func TestReclaimedIsDimmed(t *testing.T) {
	const orphan = "1f3c9ab0000000000000000000000000000000ff"
	b := board(t, taskSpec{id: orphan, title: "Design login flow", status: task.StatusDone})

	got := render.Reclaimed("a4", mustResolve(t, b, orphan), render.Options{Color: true})
	if !strings.HasPrefix(got, "\x1b[2m") {
		t.Errorf("Reclaimed = %q, want it dimmed", got)
	}
}
