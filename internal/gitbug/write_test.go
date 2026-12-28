package gitbug_test

import (
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// TestCreateWritesItsLabelsInOneCommit pins the creation shape: a task and the
// labels that place it on the board reach the repository together, so a
// failure can never leave a task without its alias, order or parent.
func TestCreateWritesItsLabelsInOneCommit(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	labels := []string{"t:alias:ab1", "t:ord:m", "t:cat:backend"}
	id, err := r.Create("Build authentication", "JWT, RS256.", labels)
	if err != nil {
		t.Fatal(err)
	}

	if got := labelsOf(t, r, id); !sameLabels(got, labels) {
		t.Errorf("labels = %v, want %v", got, labels)
	}
	if got := testrepo.WriteCount(t, dir, id); got != 1 {
		t.Errorf("the new task took %d commits, want 1", got)
	}
}

func TestSetLabelsAddsAndRemoves(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	id, err := r.Create("Build authentication", "", []string{"t:alias:ab1", "t:ord:m"})
	if err != nil {
		t.Fatal(err)
	}

	if err := r.SetLabels(id, []string{"t:status:in-progress", "urgent"}, []string{"t:ord:m"}); err != nil {
		t.Fatal(err)
	}

	want := []string{"t:alias:ab1", "t:status:in-progress", "urgent"}
	if got := labelsOf(t, r, id); !sameLabels(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
}

// TestSetLabelsToleratesRedundantChanges pins that a caller does not have to
// know a task's current labels to set one: adding a label it already carries
// and removing one it never had are both no-ops, not errors — and no-ops in
// the repository too, not operations recording that nothing happened.
// git-bug appends a label change whatever it says, so this is the check that
// keeps a removal list a caller named defensively out of the timeline.
func TestSetLabelsToleratesRedundantChanges(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	id, err := r.Create("Build authentication", "", []string{"t:alias:ab1"})
	if err != nil {
		t.Fatal(err)
	}

	if err := r.SetLabels(id, []string{"t:alias:ab1"}, []string{"t:cat:backend"}); err != nil {
		t.Fatalf("redundant SetLabels: %v", err)
	}

	want := []string{"t:alias:ab1"}
	if got := labelsOf(t, r, id); !sameLabels(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
	if got := testrepo.WriteCount(t, dir, id); got != 1 {
		t.Errorf("the task took %d commits, want the 1 that created it", got)
	}
}

// A label named on both sides stays: git-bug adds before it removes, so the
// removal would win and the label be lost.
func TestSetLabelsKeepsALabelNamedOnBothSides(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	id, err := r.Create("Build authentication", "", []string{"t:alias:ab1", "t:ord:m"})
	if err != nil {
		t.Fatal(err)
	}
	both := []string{"t:ord:m", "t:parent:x"}
	if err := r.SetLabels(id, both, both); err != nil {
		t.Fatal(err)
	}

	want := []string{"t:alias:ab1", "t:ord:m", "t:parent:x"}
	if got := labelsOf(t, r, id); !sameLabels(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
}

// A change that is only partly redundant is still made: the half that has an
// effect is written, and only it.
func TestSetLabelsKeepsTheHalfThatHasAnEffect(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	id, err := r.Create("Build authentication", "", []string{"t:alias:ab1", "t:status:in-review"})
	if err != nil {
		t.Fatal(err)
	}

	// Of these, only the in-review removal has anything to do.
	err = r.SetLabels(id, []string{"t:alias:ab1"},
		[]string{"t:status:in-progress", "t:status:in-review", "t:status:cancelled"})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"t:alias:ab1"}
	if got := labelsOf(t, r, id); !sameLabels(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
	if got := testrepo.WriteCount(t, dir, id); got != 2 {
		t.Errorf("the task took %d commits, want 2: the creation and the one real change", got)
	}
}

// TestSetClosedClosesAndReopens pins the other half of a status change: the
// entity's own open/closed state, which no label can stand in for.
func TestSetClosedClosesAndReopens(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	id, err := r.Create("Build authentication", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if closedOf(t, r, id) {
		t.Fatal("a new task is closed, want it open")
	}

	for _, want := range []bool{true, false} {
		if err := r.SetClosed(id, want); err != nil {
			t.Fatalf("SetClosed(%v): %v", want, err)
		}
		if got := closedOf(t, r, id); got != want {
			t.Errorf("closed = %v, want %v", got, want)
		}
	}
}

// Setting the state a task is already in writes nothing, so a caller never has
// to read the task first — the same contract SetLabels keeps.
func TestSetClosedToleratesTheStateItIsAlreadyIn(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	id, err := r.Create("Build authentication", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetClosed(id, false); err != nil {
		t.Fatalf("SetClosed on an already open task: %v", err)
	}

	if got := testrepo.WriteCount(t, dir, id); got != 1 {
		t.Errorf("the task took %d commits, want the 1 that created it", got)
	}
}

// TestSetTitleAndDescriptionEditTheTaskInPlace pins the two free-text writes.
// The description is the create operation's message — git-bug's first-comment
// convention — so editing it leaves the task with no comments at all, and the
// text still reads back as the description rather than as a reply to itself.
func TestSetTitleAndDescriptionEditTheTaskInPlace(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	id, err := r.Create("Build authentication", "JWT, RS256.", []string{"t:alias:ab1"})
	if err != nil {
		t.Fatal(err)
	}

	if err := r.SetTitle(id, "Build authorization"); err != nil {
		t.Fatal(err)
	}
	if err := r.SetDescription(id, "Ed25519 instead."); err != nil {
		t.Fatal(err)
	}

	got := snapshotOf(t, r, id)
	if got.Title != "Build authorization" {
		t.Errorf("Title = %q, want %q", got.Title, "Build authorization")
	}
	if got.Description != "Ed25519 instead." {
		t.Errorf("Description = %q, want %q", got.Description, "Ed25519 instead.")
	}
	if n := len(got.Comments); n != 0 {
		t.Errorf("the task carries %d comments, want 0: a description is not a comment", n)
	}
	if want := []string{"t:alias:ab1"}; !sameLabels(labelsOf(t, r, id), want) {
		t.Errorf("labels = %v, want %v", labelsOf(t, r, id), want)
	}
}

// Writing the title or the description a task already has writes nothing — the
// same contract SetLabels and SetClosed keep, so a caller never has to read a
// task before setting one.
func TestSetTitleAndDescriptionTolerateTheTextTheyAlreadyHave(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	id, err := r.Create("Build authentication", "JWT, RS256.", nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := r.SetTitle(id, "Build authentication"); err != nil {
		t.Fatalf("redundant SetTitle: %v", err)
	}
	if err := r.SetDescription(id, "JWT, RS256."); err != nil {
		t.Fatalf("redundant SetDescription: %v", err)
	}

	if got := testrepo.WriteCount(t, dir, id); got != 1 {
		t.Errorf("the task took %d commits, want the 1 that created it", got)
	}
}

func TestSetTitleOnAnUnknownTaskFails(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	err = r.SetTitle("0000000000000000000000000000000000000000", "Build authentication")
	if err == nil {
		t.Fatal("SetTitle on an unknown task succeeded, want an error")
	}
	if !strings.HasPrefix(err.Error(), "tasker: ") {
		t.Errorf("error = %q, want it to carry the tasker prefix", err)
	}
}

func TestSetDescriptionOnAnUnknownTaskFails(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	err = r.SetDescription("0000000000000000000000000000000000000000", "JWT, RS256.")
	if err == nil {
		t.Fatal("SetDescription on an unknown task succeeded, want an error")
	}
	if !strings.HasPrefix(err.Error(), "tasker: ") {
		t.Errorf("error = %q, want it to carry the tasker prefix", err)
	}
}

func TestSetClosedOnAnUnknownTaskFails(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	err = r.SetClosed("0000000000000000000000000000000000000000", true)
	if err == nil {
		t.Fatal("SetClosed on an unknown task succeeded, want an error")
	}
	if !strings.HasPrefix(err.Error(), "tasker: ") {
		t.Errorf("error = %q, want it to carry the tasker prefix", err)
	}
}

func TestSetLabelsOnAnUnknownTaskFails(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	err = r.SetLabels("0000000000000000000000000000000000000000", []string{"urgent"}, nil)
	if err == nil {
		t.Fatal("SetLabels on an unknown task succeeded, want an error")
	}
	if !strings.HasPrefix(err.Error(), "tasker: ") {
		t.Errorf("error = %q, want it to carry the tasker prefix", err)
	}
}

func closeRepo(t *testing.T, r *gitbug.Repo) {
	t.Helper()
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// snapshotOf reads one task back out of the repository, the way a later tasker
// run would.
func snapshotOf(t *testing.T, r *gitbug.Repo, id string) task.Snapshot {
	t.Helper()

	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatalf("Snapshots: %v", err)
	}
	for _, s := range snaps {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("task %s is not in the repository", id)
	return task.Snapshot{}
}

// labelsOf reads one task's labels back out of the repository, sorted so a
// test compares sets rather than write order.
func labelsOf(t *testing.T, r *gitbug.Repo, id string) []string {
	t.Helper()

	out := append([]string(nil), snapshotOf(t, r, id).Labels...)
	sort.Strings(out)
	return out
}

// closedOf reads one task's open/closed state back out of the repository.
func closedOf(t *testing.T, r *gitbug.Repo, id string) bool {
	t.Helper()

	return snapshotOf(t, r, id).Closed
}

// sameLabels compares two label sets without regard to order. Both sides are
// sorted: git-bug returns a task's labels sorted, but that is its decision and
// not one these tests are about, and sorting only the expectation would make a
// comparison that silently depends on it.
func sameLabels(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}

	a := slices.Sorted(slices.Values(got))
	b := slices.Sorted(slices.Values(want))
	return slices.Equal(a, b)
}

// TestBoardWriteHoldsInterrupts pins that Ctrl+C cannot cut a board ref move
// short: every move, the command's own and End's squash, runs under a hold,
// and no hold is left open once the command ends.
func TestBoardWriteHoldsInterrupts(t *testing.T) {
	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	var held []bool
	gitbug.SetDuringMoveForTest(t, func() { held = append(held, interrupt.Held()) })

	if _, err := r.Create("Build authentication", "", []string{"t:alias:ab1"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Begin(); err != nil {
		t.Fatal(err)
	}
	id, err := r.Create("Write tests", "", []string{"t:alias:cd2"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetLabels(id, []string{"urgent"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.End("tasker: add cd2", true); err != nil {
		t.Fatal(err)
	}

	// Create, then the scope's Create and SetLabels, then End's squash.
	if len(held) < 4 {
		t.Fatalf("saw %d ref moves, want at least 4", len(held))
	}
	for i, h := range held {
		if !h {
			t.Errorf("ref move %d ran without a hold", i)
		}
	}
	if interrupt.Held() {
		t.Error("a hold is still open after the command")
	}
}

// TestSignalDuringSquashExitsAfterItLands pins that Ctrl+C never cuts End's
// squash short: a signal arriving as the squash starts ends the process only
// once the squash commit is the board's tip.
func TestSignalDuringSquashExitsAfterItLands(t *testing.T) {
	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	const message = "tasker: add two tasks"
	tipSubject := func() string {
		out, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%s", "refs/tasker/data").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	var exits []int
	var landed []bool
	send, restore := interrupt.FakeForTest(func(code int) {
		exits = append(exits, code)
		landed = append(landed, tipSubject() == message)
	})
	defer restore()

	if err := r.Begin(); err != nil {
		t.Fatal(err)
	}
	for _, alias := range []string{"ab1", "cd2"} {
		if _, err := r.Create("Task "+alias, "", []string{"t:alias:" + alias}); err != nil {
			t.Fatal(err)
		}
	}
	// send returns once the hold has taken the signal, so the process is
	// already interrupted when the squash starts.
	gitbug.SetBeforeSquashForTest(t, func() {
		send(os.Interrupt)
		if len(exits) != 0 {
			t.Errorf("the signal exited at once, during the squash: %v", exits)
		}
	})
	if _, err := r.End(message, true); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(exits, []int{130}) {
		t.Fatalf("exits = %v, want [130]", exits)
	}
	if !landed[0] {
		t.Error("the process exited before the squash landed")
	}
	if got := tipSubject(); got != message {
		t.Errorf("board tip = %q, want the squash %q", got, message)
	}
}

func TestAddCommentReadsBackAsComment(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	id, err := r.Create("A task", "The description", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.AddComment(id, "hello"); err != nil {
		t.Fatalf("AddComment: %v", err)
	}
	snap := snapshotOf(t, r, id)
	if snap.Description != "The description" || len(snap.Comments) != 1 || snap.Comments[0].Body != "hello" {
		t.Errorf("snapshot = %+v", snap)
	}
}
