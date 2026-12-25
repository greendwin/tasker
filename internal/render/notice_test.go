package render_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

func TestHeadlineNamesTheTaskAndTheVerb(t *testing.T) {
	b := fixtureBoard(t)

	if got, want := render.Headline(b, mustResolve(t, b, "ab1"), "created", render.Options{}),
		"Task ab1 created\n"; got != want {
		t.Errorf("Headline = %q, want %q", got, want)
	}
}

// TestHeadlineOfATaskWithoutAnAlias pins that the headline names a task the
// same way a row does: by its id prefix when reclamation left it without an
// alias.
func TestHeadlineOfATaskWithoutAnAlias(t *testing.T) {
	const orphan = "1f3c9ab0000000000000000000000000000000ff"
	b := board(t, taskSpec{id: orphan, title: "Lost alias", ord: "a", status: task.StatusDone})

	if got, want := render.Headline(b, mustResolve(t, b, orphan), "added", render.Options{}),
		"Task 1f3c9ab added\n"; got != want {
		t.Errorf("Headline = %q, want %q", got, want)
	}
}

// TestHeadlineColorsTheLineGreenAndTheRefTwoTone pins the mockup's palette for
// the one line every mutating command opens with.
func TestHeadlineColorsTheLineGreenAndTheRefTwoTone(t *testing.T) {
	b := fixtureBoard(t)
	got := render.Headline(b, mustResolve(t, b, "ab1"), "created", render.Options{Color: true})

	for _, want := range []string{"\x1b[32mTask", "\x1b[34mab", "\x1b[38;5;68m1", "\x1b[32m created"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q not found in %q", want, got)
		}
	}
	if stripANSI(got) != "Task ab1 created\n" {
		t.Errorf("styled headline = %q, want the plain one under the escapes", got)
	}
}

// TestOpenSubtasksListsTheWorkInTheWay pins the refusal a closing verb prints
// without --force: what it will not do, what to do instead, and the open work
// that is in the way — none of it marked, because nothing was changed.
func TestOpenSubtasksListsTheWorkInTheWay(t *testing.T) {
	b := fixtureBoard(t)
	story := mustResolve(t, b, "ab1")
	open := []*task.Task{mustResolve(t, b, "ad7"), mustResolve(t, b, "ae2")}

	got := render.OpenSubtasks(b, story, open, render.Refusal{Do: "Finish", Open: "unfinished"}, render.Options{})

	want := strings.Join([]string{
		"Task ab1 has unfinished subtasks",
		"Finish its unfinished subtasks first, or use --force",
		"",
		"Unfinished subtasks:",
		"  ad7: [~] Implement JWT tokens",
		"  ae2: [~] **review** RS256 signing",
		"",
	}, "\n")
	if got != want {
		diffLines(t, got, want)
	}
}

// Review speaks of open subtasks, not unfinished ones: only open work blocks
// a review.
func TestOpenSubtasksForReviewSaysOpen(t *testing.T) {
	t.Parallel()

	b := fixtureBoard(t)
	open := []*task.Task{mustResolve(t, b, "ad7")}

	got := render.OpenSubtasks(b, mustResolve(t, b, "ab1"), open, render.Refusal{Do: "Review", Open: "open"}, render.Options{})

	for _, want := range []string{
		"Task ab1 has open subtasks\nReview its open subtasks first, or use --force\n",
		"\nOpen subtasks:\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("OpenSubtasks = %q, want it to contain %q", got, want)
		}
	}
	if strings.Contains(got, "nfinished") {
		t.Errorf("OpenSubtasks = %q, want no \"unfinished\"", got)
	}
}

// The first line is the mockup's amber, and nothing else in the refusal is
// painted a status it does not have.
func TestOpenSubtasksWarnsInAmber(t *testing.T) {
	b := fixtureBoard(t)
	open := []*task.Task{mustResolve(t, b, "ad7")}

	got := render.OpenSubtasks(b, mustResolve(t, b, "ab1"), open, render.Refusal{Do: "Cancel", Open: "unfinished"}, render.Options{Color: true})

	if !strings.HasPrefix(got, "\x1b[93m") {
		t.Errorf("OpenSubtasks = %q, want the headline in amber", got)
	}
	if !strings.HasPrefix(stripANSI(got), "Task ab1 has unfinished subtasks\nCancel its unfinished subtasks first,") {
		t.Errorf("styled refusal = %q, want the plain one under the escapes", stripANSI(got))
	}
}

// TestReclaimedNamesTheTaskThatLostTheAlias pins the notice a creation prints
// when every two-character alias was taken: the task it was taken from no
// longer has one, so it is named by its id prefix and its title.
func TestReclaimedNamesTheTaskThatLostTheAlias(t *testing.T) {
	const orphan = "1f3c9ab0000000000000000000000000000000ff"
	b := board(t, taskSpec{id: orphan, title: "Design login flow", ord: "a", status: task.StatusDone})

	got := render.Reclaimed("a4", mustResolve(t, b, orphan), render.Options{})
	if want := "a4 reclaimed from 1f3c9ab (Design login flow)\n"; got != want {
		t.Errorf("Reclaimed = %q, want %q", got, want)
	}
}

func TestReclaimedStripsControlCharactersFromTheTitle(t *testing.T) {
	const orphan = "1f3c9ab0000000000000000000000000000000ff"
	b := board(t, taskSpec{id: orphan, title: "Red \x1b[31malert", ord: "a", status: task.StatusDone})

	got := render.Reclaimed("a4", mustResolve(t, b, orphan), render.Options{})
	if strings.ContainsRune(got, '\x1b') {
		t.Errorf("control character survived rendering: %q", got)
	}
}

func TestReclaimedIsDimmed(t *testing.T) {
	const orphan = "1f3c9ab0000000000000000000000000000000ff"
	b := board(t, taskSpec{id: orphan, title: "Design login flow", ord: "a", status: task.StatusDone})

	got := render.Reclaimed("a4", mustResolve(t, b, orphan), render.Options{Color: true})
	if !strings.HasPrefix(got, "\x1b[2m") {
		t.Errorf("Reclaimed = %q, want it dimmed", got)
	}
}

// A ref without an alias shows how much of the id has to be typed; once the
// task has left the board nothing resolves to it, and the ref is one colour.
func TestHeadlineOfATaskWithoutAnAliasShowsItsUniqueStart(t *testing.T) {
	ab1 := taskSpec{id: idAB1, alias: "ab1", title: "Story", ord: "a", status: task.StatusPending}
	b := board(t, ab1, taskSpec{id: idOrphan, title: "Lost alias", ord: "b", status: task.StatusDone})
	orphan := mustResolve(t, b, idOrphan)
	st := render.NewStyles(true)
	o := render.Options{Color: true}

	if got, want := render.Headline(b, orphan, "added", o), st.Ref("1f")+st.RefRest("3c9ab"); !strings.Contains(got, want) {
		t.Errorf("Headline = %q, want %q in it", got, want)
	}
	if got, want := render.Headline(board(t, ab1), orphan, "deleted", o), st.Ref("1f3c9ab"); !strings.Contains(got, want) {
		t.Errorf("Headline of a task off the board = %q, want %q in it", got, want)
	}
}
