package cli_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// A move of several tasks is one context tree with the moved rows marked: it
// shows the new parent, so no line repeats it.
func TestMoveOfSeveralDrawsOneTree(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	a1 := refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")
	a2 := refOf(t, mustRun(t, dir, "add", story, "Implement JWT tokens"), "added")
	b1 := refOf(t, mustRun(t, dir, "new", "Ship the installer"), "created")

	out := mustRun(t, dir, "move", a1, a2, "--parent", b1)

	treeOnly(t, out, 2)

	b := boardOf(t, dir)
	parent := resolveTask(t, b, b1)
	for _, ref := range []string{a1, a2} {
		if got := resolveTask(t, b, ref).ParentID; got != parent.ID {
			t.Errorf("task %s has parent %q, want %q", ref, got, parent.ID)
		}
	}
}

// With --root instead of --parent, the headline says so.
func TestMoveToRootSaysSo(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	a1 := refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")

	out := mustRun(t, dir, "move", a1, "--root")

	if want := "Task " + a1 + " moved to root"; !strings.HasPrefix(out, want+"\n") {
		t.Errorf("first line of %q, want %q", out, want)
	}
	if got := resolveTask(t, boardOf(t, dir), a1).ParentID; got != "" {
		t.Errorf("ParentID = %q, want empty", got)
	}
}

// A task named twice moves once and is reported as one task that moved.
func TestMoveOfATaskNamedTwice(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	a1 := refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")

	out := mustRun(t, dir, "move", a1, a1, "--root")

	if want := "Task " + a1 + " moved to root"; !strings.HasPrefix(out, want+"\n") {
		t.Errorf("first line of %q, want %q", out, want)
	}
	if strings.Contains(out, "already there") {
		t.Errorf("the second mention is reported too:\n%s", out)
	}
}

// Tasks moved together cannot end up beneath each other (o2/b263a52): they share
// one destination, and a task above it is refused before anything is written,
// wherever it stands among the refs.
func TestMoveTogetherRefusesATaskAboveTheDestination(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	above := refOf(t, mustRun(t, dir, "new", "Above"), "created")
	dest := refOf(t, mustRun(t, dir, "add", above, "Destination"), "added")
	other := refOf(t, mustRun(t, dir, "new", "Other"), "created")

	for _, refs := range [][]string{{above, other}, {other, above}} {
		out, errOut, code := run(t, dir, append(append([]string{"move"}, refs...), "--parent", dest)...)
		if code == 0 {
			t.Errorf("move %v was accepted:\n%s%s", refs, out, errOut)
		}
		if got := resolveTask(t, boardOf(t, dir), other).ParentID; got != "" {
			t.Errorf("move %v moved the other task before the refusal", refs)
		}
	}
}

// A move that asks for the parent the task already has is reported as such,
// with no row marked and nothing written.
func TestMoveThatChangesNothingSaysSo(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	a1 := refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")
	before := resolveTask(t, boardOf(t, dir), a1).Ord

	out := mustRun(t, dir, "move", a1, "--parent", story)

	if want := "Task " + a1 + " was already there"; !strings.HasPrefix(out, want+"\n") {
		t.Errorf("first line of %q, want %q", out, want)
	}
	if strings.Contains(out, "<<<") {
		t.Errorf("output marks a row the command did not change:\n%s", out)
	}
	if got := resolveTask(t, boardOf(t, dir), a1).Ord; got != before {
		t.Errorf("Ord = %q, want it untouched at %q", got, before)
	}
}

// Neither --parent nor --root, or both together, are each refused before the
// repository is even opened, with a message naming the two flags.
func TestMoveNeedsExactlyOneDestination(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a1 := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

	for name, args := range map[string][]string{
		"neither": {"move", a1},
		"both":    {"move", a1, "--parent", a1, "--root"},
	} {
		t.Run(name, func(t *testing.T) {
			out, errOut, code := run(t, dir, args...)
			if code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
			if !strings.Contains(errOut, "--parent") || !strings.Contains(errOut, "--root") {
				t.Errorf("stderr = %q, want it to name both --parent and --root", errOut)
			}
		})
	}
}

// Every reference is resolved and checked before the first write, so a bad
// one later in the list leaves an earlier one untouched.
func TestMoveValidatesEveryReferenceBeforeWriting(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a1 := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	before := resolveTask(t, boardOf(t, dir), a1).ParentID

	out, errOut, code := run(t, dir, "move", a1, "nope", "--root")
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if want := "tasker: no task matching \"nope\"\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if got := resolveTask(t, boardOf(t, dir), a1).ParentID; got != before {
		t.Errorf("ParentID = %q, want it untouched at %q", got, before)
	}
}

// j6: a task moved out to the root stays under its old story's category.
func TestMoveToRootKeepsCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "features")

	story := refOf(t, mustRun(t, dir, "new", "Build authentication", "--cat", "features"), "created")
	a1 := refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")

	out := mustRun(t, dir, "move", a1, "--root")

	if !strings.Contains(out, "features") || strings.Contains(out, "(uncategorized)") {
		t.Errorf("moved task left its category:\n%s", out)
	}
	if !strings.Contains(out, "\n  "+a1+": ") {
		t.Errorf("moved task is not a root under the features header:\n%s", out)
	}
}

// --parent accepts a category when no task matches; the moved tasks become
// root stories of it.
func TestMoveParentAcceptsCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	mustRun(t, dir, "cat", "new", "Features")
	story := refOf(t, mustRun(t, dir, "new", "Parent"), "created")
	a := refOf(t, mustRun(t, dir, "add", story, "Child A"), "added")
	b := refOf(t, mustRun(t, dir, "new", "Other"), "created")

	mustRun(t, dir, "move", a, b, "--parent", "feat")

	bd := boardOf(t, dir)
	for _, ref := range []string{a, b} {
		tk := resolveTask(t, bd, ref)
		if tk.ParentID != "" || tk.CatID == "" || bd.CategoryByID[tk.CatID].Name != "Features" {
			t.Errorf("task %s: parent %q, cat %q; want root story in Features", ref, tk.ParentID, tk.CatID)
		}
	}
}

// A task matching the ref wins over a category of the same name.
func TestMoveParentPrefersTaskOverCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Parent"), "created")
	other := refOf(t, mustRun(t, dir, "new", "Other"), "created")
	mustRun(t, dir, "cat", "new", story)

	mustRun(t, dir, "move", other, "--parent", story)

	bd := boardOf(t, dir)
	if got := resolveTask(t, bd, other).ParentID; got != resolveTask(t, bd, story).ID {
		t.Errorf("ParentID = %q, want the task %s", got, story)
	}
}

// Open work moved under a finished story pulls the story back, and the tree
// marks its row beside the moved task's.
func TestMoveUnderADoneStoryMarksThePulledStory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	mustRun(t, dir, "done", story)
	x := refOf(t, mustRun(t, dir, "new", "Ship the installer"), "created")

	out := mustRun(t, dir, "move", x, "--parent", story)

	if n := strings.Count(out, "<<<"); n != 2 {
		t.Errorf("output carries %d highlights, want 2 (the task and the story):\n%s", n, out)
	}
	marked := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "<<<") {
			marked["Build authentication"] = marked["Build authentication"] || strings.Contains(line, "Build authentication")
			marked["Ship the installer"] = marked["Ship the installer"] || strings.Contains(line, "Ship the installer")
		}
	}
	if !marked["Build authentication"] || !marked["Ship the installer"] {
		t.Errorf("the pulled story and the moved task are not both marked:\n%s", out)
	}
	if got := resolveTask(t, boardOf(t, dir), story).Status; got != task.StatusInProgress {
		t.Errorf("story is %v, want in-progress", got)
	}
}
