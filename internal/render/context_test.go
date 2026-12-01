package render_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// TestContextShowsAncestorsAndMarksAffected is the shape every mutating
// command prints: the affected task, the chain that holds it, and nothing
// else. bh2 is a root the write never touched, so it does not appear; ac3 is
// a closed sibling of an ancestor, so it does not either.
func TestContextShowsAncestorsAndMarksAffected(t *testing.T) {
	b := fixtureBoard(t)
	got := render.Context(b, []*task.Task{mustResolve(t, b, "ae2")}, render.Options{
		Highlight: map[string]bool{mustResolve(t, b, "ae2").ID: true},
	})

	want := "\n" +
		pad("backend", "1 story") + "\n" +
		pad("  ab1: [~] Build authentication", "(+3 subtasks)") + "\n" +
		pad("    ad7: [~] **review** Implement JWT tokens", "") + "\n" +
		pad("      ae2:     RS256 signing", "<<<") + "\n"
	diffLines(t, got, want)
}

// TestContextKeepsTheOpenChildrenOfAnAncestor pins the other half of
// print_parents_with_opened: an ancestor brings its open children along, so
// the affected task is read next to the work that sits beside it.
func TestContextKeepsTheOpenChildrenOfAnAncestor(t *testing.T) {
	specs := fixtureSpecs()
	specs[1].status = task.StatusPending // ac3, ad7's sibling, is open now

	b := board(t, specs...)
	got := render.Context(b, []*task.Task{mustResolve(t, b, "ae2")}, render.Options{})

	want := "\n" +
		pad("backend", "1 story") + "\n" +
		pad("  ab1: [~] Build authentication", "") + "\n" +
		pad("    ac3:     Design login flow", "") + "\n" +
		pad("    ad7: [~] **review** Implement JWT tokens", "") + "\n" +
		pad("      ae2:     RS256 signing", "") + "\n"
	diffLines(t, got, want)
}

// TestContextShowsAnAffectedClosedTask pins the one exception to hiding
// closed tasks: the verb that just closed a task has to be able to show what
// it did.
func TestContextShowsAnAffectedClosedTask(t *testing.T) {
	b := fixtureBoard(t)
	ac3 := mustResolve(t, b, "ac3")

	got := render.Context(b, []*task.Task{ac3}, render.Options{
		Highlight: map[string]bool{ac3.ID: true},
	})

	want := "\n" +
		pad("backend", "1 story") + "\n" +
		pad("  ab1: [~] Build authentication", "(+3 subtasks)") + "\n" +
		pad("    ac3: [x] Design login flow", "<<<") + "\n" +
		pad("    ad7: [~] **review** Implement JWT tokens", "(+1 subtasks)") + "\n"
	diffLines(t, got, want)
}

// TestContextUnionsEveryAffectedTask pins that a command touching tasks in
// two different trees prints one tree covering both, in board order, with
// every one of them marked.
func TestContextUnionsEveryAffectedTask(t *testing.T) {
	b := fixtureBoard(t)
	ae2, bh2 := mustResolve(t, b, "ae2"), mustResolve(t, b, "bh2")

	got := render.Context(b, []*task.Task{bh2, ae2}, render.Options{
		Highlight: map[string]bool{ae2.ID: true, bh2.ID: true},
	})

	want := "\n" +
		pad("backend", "1 story") + "\n" +
		pad("  ab1: [~] Build authentication", "(+3 subtasks)") + "\n" +
		pad("    ad7: [~] **review** Implement JWT tokens", "") + "\n" +
		pad("      ae2:     RS256 signing", "<<<") + "\n" +
		"\n" +
		pad("(uncategorized)", "1 story") + "\n" +
		pad("  bh2:     Rate limiting", "(+2 subtasks) <<<") + "\n"
	diffLines(t, got, want)
}

func TestContextWithoutColorHasNoEscapes(t *testing.T) {
	b := fixtureBoard(t)
	out := render.Context(b, []*task.Task{mustResolve(t, b, "ae2")}, render.Options{})
	if strings.ContainsRune(out, '\x1b') {
		t.Errorf("escape sequence in plain output: %q", out)
	}
}

func TestContextWithColorStaysAligned(t *testing.T) {
	b := fixtureBoard(t)
	affected := []*task.Task{mustResolve(t, b, "ae2")}

	plain := render.Context(b, affected, render.Options{})
	colored := render.Context(b, affected, render.Options{Color: true})

	if !strings.Contains(colored, "\x1b[") {
		t.Error("no styling emitted")
	}
	if got := stripANSI(colored); got != plain {
		diffLines(t, got, plain)
	}
}
