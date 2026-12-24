package cli_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// `order <anchor> <ref>...` reports which tasks it grouped, in the order
// given, and draws one context tree with the moved rows marked and the
// anchor's row left unmarked — it did not move.
func TestOrderReportsWhatItGroupedAndDrawsOneTree(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	t1 := refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")
	t2 := refOf(t, mustRun(t, dir, "add", story, "Implement JWT tokens"), "added")
	t3 := refOf(t, mustRun(t, dir, "add", story, "Session storage"), "added")

	// Children are created with sequential keys, each KeyAfter the last. Using
	// the last child as the anchor and naming the other two in their original
	// order makes assignChain reuse t1's key for nothing — both t1 and t2 land
	// after t3's key, past where either of their own keys already sat, so both
	// are rewritten.
	out := mustRun(t, dir, "order", t3, t1, t2)

	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	want := "Grouping after " + t3 + ": " + t1 + ", " + t2
	if lines[0] != want {
		t.Errorf("first line = %q, want %q", lines[0], want)
	}
	if n := strings.Count(out, "<<<"); n != 2 {
		t.Errorf("output carries %d highlights, want 2:\n%s", n, out)
	}
	for _, line := range lines {
		if strings.Contains(line, t3+":") && strings.Contains(line, "<<<") {
			t.Errorf("the anchor's row is marked, want it left unmarked: %q", line)
		}
	}
	// One tree for the whole run, not one per task.
	if n := strings.Count(out, "\n\n"); n != 1 {
		t.Errorf("output holds %d trees, want 1:\n%s", n, out)
	}

	b := boardOf(t, dir)
	kids := b.Children[resolveTask(t, b, story).ID]
	if len(kids) != 3 {
		t.Fatalf("children = %d, want 3", len(kids))
	}
	if kids[0].Alias != t3 || kids[1].Alias != t1 || kids[2].Alias != t2 {
		t.Fatalf("children order = %q, %q, %q; want %s, %s, %s",
			kids[0].Alias, kids[1].Alias, kids[2].Alias, t3, t1, t2)
	}
}

// An order that already holds says so instead of printing "Grouping after"
// over a tree with no row marked: the only thing wrong with naming an
// already-grouped task is that the user had to look for the missing "<<<"
// to find that out.
func TestOrderThatAlreadyHoldsSaysSo(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	t1 := refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")
	t2 := refOf(t, mustRun(t, dir, "add", story, "Implement JWT tokens"), "added")
	// t2 was created right after t1, so asking to group it there again is
	// asking for the arrangement the board already has.

	out := mustRun(t, dir, "order", t1, t2)

	want := "Already after " + t1 + ": " + t2
	if !strings.HasPrefix(out, want+"\n") {
		t.Errorf("first line of %q, want %q", out, want)
	}
	if strings.Contains(out, "<<<") {
		t.Errorf("output marks a row the command did not change:\n%s", out)
	}
}

// `order --front <ref>...` says which tasks it led to the front.
func TestOrderFrontSaysSo(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	first := refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")
	second := refOf(t, mustRun(t, dir, "add", story, "Implement JWT tokens"), "added")

	out := mustRun(t, dir, "order", "--front", second)

	if want := "Moved to the front: " + second; !strings.HasPrefix(out, want+"\n") {
		t.Errorf("first line of %q, want %q", out, want)
	}
	if n := strings.Count(out, "<<<"); n != 1 {
		t.Errorf("output carries %d highlights, want 1:\n%s", n, out)
	}

	b := boardOf(t, dir)
	kids := b.Children[resolveTask(t, b, story).ID]
	if len(kids) != 2 || kids[0].Alias != second || kids[1].Alias != first {
		t.Fatalf("children = %q, %q; want %s then %s", kids[0].Alias, kids[1].Alias, second, first)
	}
}

// `order --front` that already holds says so too, matching the anchored
// path's voice.
func TestOrderFrontThatAlreadyHoldsSaysSo(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	_ = refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")
	second := refOf(t, mustRun(t, dir, "add", story, "Implement JWT tokens"), "added")
	// Leading with second once gives it the key PlaceFront's own math would
	// assign it; asking again for the same thing is then a true no-op, not
	// merely a task that already happens to sort first.
	mustRun(t, dir, "order", "--front", second)

	out := mustRun(t, dir, "order", "--front", second)

	want := "Already at the front: " + second
	if !strings.HasPrefix(out, want+"\n") {
		t.Errorf("first line of %q, want %q", out, want)
	}
	if strings.Contains(out, "<<<") {
		t.Errorf("output marks a row the command did not change:\n%s", out)
	}
}

// A single reference with no --front is not an instruction: there is
// nothing to place it after.
func TestOrderWithOneRefIsRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a1 := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

	out, errOut, code := run(t, dir, "order", a1)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if !strings.Contains(errOut, "--front") {
		t.Errorf("stderr = %q, want it to name --front as the other thing this might have meant", errOut)
	}
}

// Every reference is resolved before the first write, so a bad one leaves
// the whole run unwritten.
func TestOrderValidatesEveryReferenceBeforeWriting(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	a1 := refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")
	before := resolveTask(t, boardOf(t, dir), a1).Ord

	out, errOut, code := run(t, dir, "order", a1, "nope")
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if want := "tasker: no task matching \"nope\"\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if got := resolveTask(t, boardOf(t, dir), a1).Ord; got != before {
		t.Errorf("Ord = %q, want it untouched at %q", got, before)
	}
}

// e9: a root story from another category joins the anchor's, so it is a move,
// not "Already after".
func TestOrderMovesARootStoryAcrossCategories(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	mustRun(t, dir, "cat", "new", "one")
	mustRun(t, dir, "cat", "new", "two")
	s1 := refOf(t, mustRun(t, dir, "new", "S1", "--cat", "one"), "created")
	x := refOf(t, mustRun(t, dir, "new", "X", "--cat", "two"), "created")

	out := mustRun(t, dir, "order", s1, x)

	if strings.Contains(out, "Already after") {
		t.Errorf("output says the order already holds:\n%s", out)
	}
	if want := "Grouping after " + s1 + ": " + x; !strings.HasPrefix(out, want+"\n") {
		t.Errorf("first line of %q, want %q", out, want)
	}
}
