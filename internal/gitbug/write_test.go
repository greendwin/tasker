package gitbug_test

import (
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// TestCreateWritesItsLabelsInOneCommit pins the creation shape: a task and the
// labels that place it on the board reach the repository together, so a
// failure can never leave a task without its alias, order or parent.
func TestCreateWritesItsLabelsInOneCommit(t *testing.T) {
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
	if got := commitCount(t, dir, id); got != 1 {
		t.Errorf("the new task took %d commits, want 1", got)
	}
}

func TestSetLabelsAddsAndRemoves(t *testing.T) {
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
	if got := commitCount(t, dir, id); got != 1 {
		t.Errorf("the task took %d commits, want the 1 that created it", got)
	}
}

// A change that is only partly redundant is still made: the half that has an
// effect is written, and only it.
func TestSetLabelsKeepsTheHalfThatHasAnEffect(t *testing.T) {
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
	if got := commitCount(t, dir, id); got != 2 {
		t.Errorf("the task took %d commits, want 2: the creation and the one real change", got)
	}
}

// TestSetClosedClosesAndReopens pins the other half of a status change: the
// entity's own open/closed state, which no label can stand in for.
func TestSetClosedClosesAndReopens(t *testing.T) {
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

	if got := commitCount(t, dir, id); got != 1 {
		t.Errorf("the task took %d commits, want the 1 that created it", got)
	}
}

// TestSetTitleAndDescriptionEditTheTaskInPlace pins the two free-text writes.
// The description is the create operation's message — git-bug's first-comment
// convention — so editing it leaves the task with no comments at all, and the
// text still reads back as the description rather than as a reply to itself.
func TestSetTitleAndDescriptionEditTheTaskInPlace(t *testing.T) {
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

	if got := commitCount(t, dir, id); got != 1 {
		t.Errorf("the task took %d commits, want the 1 that created it", got)
	}
}

func TestSetTitleOnAnUnknownTaskFails(t *testing.T) {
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

	snaps, err := r.Snapshots()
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

// commitCount is how many commits the entity's own ref carries, which is how
// many separate writes built it.
func commitCount(t *testing.T, dir, id string) int {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	cmd := exec.Command("git", "rev-list", "--count", "refs/bugs/"+id)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-list: %v", err)
	}

	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("parsing %q: %v", out, err)
	}
	return n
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
