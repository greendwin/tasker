package app_test

import (
	"errors"
	"math/rand"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// A status is two things at once: git-bug's open/closed state and an optional
// t:status: label. Walking one task through every verb pins both, because a
// status that happens to read right over a stale label is a defect waiting for
// the next writer.
func TestStartReviewDoneCancelReopen(t *testing.T) {
	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Build authentication", "") })

	steps := []struct {
		verb   string
		to     task.Status
		closed bool
		labels []string
	}{
		{"start", task.StatusInProgress, false, []string{"t:status:in-progress"}},
		{"review", task.StatusInReview, false, []string{"t:status:in-review"}},
		{"done", task.StatusDone, true, nil},
		{"cancel", task.StatusCancelled, true, []string{"t:status:cancelled"}},
		{"reopen", task.StatusPending, false, nil},
	}

	for _, s := range steps {
		t.Run(s.verb, func(t *testing.T) {
			if got := setStatus(t, dir, id, s.to, false); !slices.Equal(got, []string{id}) {
				t.Fatalf("SetStatus changed %v, want just the named task %s", got, id)
			}
			if got := boardOf(t, dir).Tasks[id].Status; got != s.to {
				t.Errorf("Status = %v, want %v", got, s.to)
			}
			closed, labels := statusLabelsOf(t, dir, id)
			if closed != s.closed {
				t.Errorf("the entity is closed = %v, want %v", closed, s.closed)
			}
			if !slices.Equal(labels, s.labels) {
				t.Errorf("t:status: labels = %v, want %v", labels, s.labels)
			}
		})
	}
}

// A task already in the asked-for status is left alone: the command reports it,
// and nothing is written, so a repeated verb does not add a commit.
func TestSetStatusIsANoOpWhenTheTaskIsAlreadyThere(t *testing.T) {
	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Build authentication", "") })
	setStatus(t, dir, id, task.StatusInProgress, false)

	withApp(t, dir, func(a *app.App) {
		changed, err := a.SetStatus(id, task.StatusInProgress, false)
		if err != nil {
			t.Fatalf("SetStatus: %v", err)
		}
		if len(changed) != 0 {
			t.Errorf("SetStatus changed %d tasks, want none", len(changed))
		}
	})
}

// A transition names every status label it wants gone, whether or not the task
// has one, so that no stale label can survive it. That defensiveness must not
// reach the repository: finishing a pending task has one thing to write, and
// writing a second operation that records nothing would put it in the entity's
// timeline for good.
func TestDoneOnAPendingTaskWritesOnlyTheStateChange(t *testing.T) {
	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Build authentication", "") })

	setStatus(t, dir, id, task.StatusDone, false)

	if got := commitCount(t, dir, id); got != 2 {
		t.Errorf("the task took %d commits, want 2: the creation and the close", got)
	}
}

// The other side of that defensiveness: a label the task's status does not
// reflect is still removed. A closed task reads as done whatever open-state
// label it kept, so reopening one that kept "in-review" has to take the label
// with it — otherwise the task comes back reading in-review, not pending.
func TestATransitionRemovesAStaleStatusLabel(t *testing.T) {
	dir := testrepo.New(t)
	id := createClosedWithLabel(t, dir, "Build authentication", task.StatusPrefix+"in-review")

	if got := boardOf(t, dir).Tasks[id].Status; got != task.StatusDone {
		t.Fatalf("the seeded task = %v, want done: closed wins over the stale label", got)
	}

	setStatus(t, dir, id, task.StatusPending, false)

	if got := boardOf(t, dir).Tasks[id].Status; got != task.StatusPending {
		t.Errorf("Status = %v, want pending: the stale label survived the transition", got)
	}
	if _, labels := statusLabelsOf(t, dir, id); len(labels) != 0 {
		t.Errorf("t:status: labels = %v, want none", labels)
	}
}

// Finishing the last open child is what closes the work above it, all the way
// up for as long as every child of each ancestor is accounted for.
func TestLastChildDoneClosesParentAndGrandparent(t *testing.T) {
	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)

	if got := setStatus(t, dir, first, task.StatusDone, false); !slices.Equal(got, []string{first}) {
		t.Fatalf("finishing the first subtask changed %v, want only it: its sibling is still open", got)
	}
	b := boardOf(t, dir)
	if b.Tasks[parent].Status != task.StatusPending || b.Tasks[story].Status != task.StatusPending {
		t.Fatalf("parent = %v, story = %v, want both still pending",
			b.Tasks[parent].Status, b.Tasks[story].Status)
	}

	got := setStatus(t, dir, second, task.StatusDone, false)
	if want := []string{second, parent, story}; !slices.Equal(got, want) {
		t.Fatalf("SetStatus changed %v, want %v: the named task first, then upward", got, want)
	}

	b = boardOf(t, dir)
	for _, id := range []string{first, second, parent, story} {
		if b.Tasks[id].Status != task.StatusDone {
			t.Errorf("task %s = %v, want done", id, b.Tasks[id].Status)
		}
	}
}

// A cancelled child is accounted for too: it is work that will not be done, not
// work still outstanding, so it does not hold its parent open.
func TestParentWithACancelledChildStillAutoCloses(t *testing.T) {
	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)

	setStatus(t, dir, first, task.StatusCancelled, false)
	if got := boardOf(t, dir).Tasks[parent].Status; got != task.StatusPending {
		t.Fatalf("parent = %v after one child was cancelled, want pending: the other child is open", got)
	}

	setStatus(t, dir, second, task.StatusDone, false)

	b := boardOf(t, dir)
	if got := b.Tasks[first].Status; got != task.StatusCancelled {
		t.Errorf("the cancelled child = %v, want it left cancelled", got)
	}
	for _, id := range []string{parent, story} {
		if b.Tasks[id].Status != task.StatusDone {
			t.Errorf("task %s = %v, want done", id, b.Tasks[id].Status)
		}
	}
}

// Picking a closed subtask back up reopens the chain that was closed above it.
// The ancestors come back as in-progress rather than pending: work has started
// beneath them, which is what in-progress means.
func TestReopeningAChildReopensAncestorsAsInProgress(t *testing.T) {
	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)
	setStatus(t, dir, first, task.StatusDone, false)
	setStatus(t, dir, second, task.StatusDone, false)

	got := setStatus(t, dir, first, task.StatusInProgress, false)
	if want := []string{first, parent, story}; !slices.Equal(got, want) {
		t.Fatalf("SetStatus changed %v, want %v", got, want)
	}

	b := boardOf(t, dir)
	for _, id := range []string{first, parent, story} {
		if b.Tasks[id].Status != task.StatusInProgress {
			t.Errorf("task %s = %v, want in-progress", id, b.Tasks[id].Status)
		}
	}
	if got := b.Tasks[second].Status; got != task.StatusDone {
		t.Errorf("the sibling = %v, want it left done", got)
	}
}

// Reopening stops at the first ancestor that is already open. Such an ancestor
// was never closed by the task being picked back up, so it says nothing about
// it: a story still pending over other work does not become in-progress because
// one branch beneath it resumed, and the chain above it is not touched either.
func TestReopeningStopsAtTheFirstAncestorThatIsAlreadyOpen(t *testing.T) {
	dir := testrepo.New(t)

	// A second, open task under the story is what keeps the story open while
	// the branch beside it closes: without it the story would close too, and
	// the stop condition would never be reached.
	var story, branch, sub, other string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Build authentication", "")
		branch = mustCreate(t, a, "Implement JWT tokens", story)
		sub = mustCreate(t, a, "RS256 signing", branch)
		other = mustCreate(t, a, "Write the docs", story)
	})

	setStatus(t, dir, sub, task.StatusDone, false)
	if got := boardOf(t, dir).Tasks[story].Status; got != task.StatusPending {
		t.Fatalf("story = %v, want it still pending with other work open", got)
	}

	got := setStatus(t, dir, sub, task.StatusInProgress, false)
	if want := []string{sub, branch}; !slices.Equal(got, want) {
		t.Fatalf("SetStatus changed %v, want %v: the open story is where it stops", got, want)
	}

	b := boardOf(t, dir)
	if got := b.Tasks[story].Status; got != task.StatusPending {
		t.Errorf("story = %v, want it left pending", got)
	}
	if got := b.Tasks[other].Status; got != task.StatusPending {
		t.Errorf("the untouched task = %v, want it left pending", got)
	}
}

// Finishing a task with open work under it is almost always a mistake, so it
// has to be asked for twice. The refusal names what is in the way and writes
// nothing at all.
func TestDoneWithOpenDescendantsNeedsForce(t *testing.T) {
	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)

	withApp(t, dir, func(a *app.App) {
		_, err := a.SetStatus(story, task.StatusDone, false)

		var needsForce *app.NeedsForceError
		if !errors.As(err, &needsForce) {
			t.Fatalf("SetStatus err = %v, want a *NeedsForceError", err)
		}
		if !errors.Is(err, app.ErrNeedsForce) {
			t.Errorf("errors.Is(err, ErrNeedsForce) = false, want it to match the sentinel")
		}
		if needsForce.Task.ID != story {
			t.Errorf("the refusal names %s, want the task that was asked for, %s", needsForce.Task.ID, story)
		}
		if want := []string{parent, first, second}; !slices.Equal(idsOf(needsForce.Open), want) {
			t.Errorf("open descendants = %v, want %v", idsOf(needsForce.Open), want)
		}
	})

	b := boardOf(t, dir)
	for _, id := range []string{story, parent, first, second} {
		if b.Tasks[id].Status != task.StatusPending {
			t.Errorf("task %s = %v after the refusal, want it untouched at pending", id, b.Tasks[id].Status)
		}
	}

	got := setStatus(t, dir, story, task.StatusDone, true)
	if want := []string{story, parent, first, second}; !slices.Equal(got, want) {
		t.Fatalf("forced SetStatus changed %v, want %v", got, want)
	}
	b = boardOf(t, dir)
	for _, id := range []string{story, parent, first, second} {
		if b.Tasks[id].Status != task.StatusDone {
			t.Errorf("task %s = %v, want done", id, b.Tasks[id].Status)
		}
	}
}

// Cancelling cascades the same way, with the same gate, and leaves finished
// work finished: cancelling a story does not retract what was already done
// under it.
func TestCancelWithOpenDescendantsNeedsForce(t *testing.T) {
	dir := testrepo.New(t)
	story, parent, first, second := seedTree(t, dir)
	setStatus(t, dir, first, task.StatusDone, false)

	withApp(t, dir, func(a *app.App) {
		_, err := a.SetStatus(story, task.StatusCancelled, false)
		if !errors.Is(err, app.ErrNeedsForce) {
			t.Fatalf("SetStatus err = %v, want ErrNeedsForce", err)
		}
	})
	if got := boardOf(t, dir).Tasks[story].Status; got != task.StatusPending {
		t.Fatalf("story = %v after the refusal, want it untouched at pending", got)
	}

	got := setStatus(t, dir, story, task.StatusCancelled, true)
	if want := []string{story, parent, second}; !slices.Equal(got, want) {
		t.Fatalf("forced SetStatus changed %v, want %v: the done subtask is not open work", got, want)
	}

	b := boardOf(t, dir)
	if got := b.Tasks[first].Status; got != task.StatusDone {
		t.Errorf("the finished subtask = %v, want it left done", got)
	}
	for _, id := range []string{story, parent, second} {
		if b.Tasks[id].Status != task.StatusCancelled {
			t.Errorf("task %s = %v, want cancelled", id, b.Tasks[id].Status)
		}
	}
}

// withApp opens the repository for one unit of work and closes it again, which
// is what a command run does. Alias allocation is seeded so the tasks a test
// makes are the same every run.
func withApp(t *testing.T, dir string, fn func(*app.App)) {
	t.Helper()

	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("OpenWithRand: %v", err)
	}
	defer closeApp(t, a)

	fn(a)
}

func mustCreate(t *testing.T, a *app.App, title, parentID string) string {
	t.Helper()

	c, err := a.Create(title, parentID, "", "")
	if err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
	return c.Task.ID
}

// seedTree creates the three-level tree the cascade rules are written about: a
// story, one task beneath it, and two subtasks beneath that.
func seedTree(t *testing.T, dir string) (story, parent, first, second string) {
	t.Helper()

	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Build authentication", "")
		parent = mustCreate(t, a, "Implement JWT tokens", story)
		first = mustCreate(t, a, "RS256 signing", parent)
		second = mustCreate(t, a, "Key rotation", parent)
	})
	return story, parent, first, second
}

// setStatus applies one status change in its own session and returns the ids of
// the tasks it changed, in the order SetStatus reported them.
func setStatus(t *testing.T, dir, ref string, s task.Status, force bool) []string {
	t.Helper()

	var out []string
	withApp(t, dir, func(a *app.App) {
		changed, err := a.SetStatus(ref, s, force)
		if err != nil {
			t.Fatalf("SetStatus(%s, %v, force=%v): %v", ref, s, force, err)
		}
		out = idsOf(changed)
	})
	return out
}

// boardOf reads the repository back, the way a second tasker run would.
func boardOf(t *testing.T, dir string) *task.Board {
	t.Helper()

	var b *task.Board
	withApp(t, dir, func(a *app.App) { b = a.Board() })
	return b
}

// statusLabelsOf reads one task's storage-level state: whether the entity is
// closed, and the t:status: labels it carries, sorted. The board hides both
// behind a derived status, and the point of asking is to see what was written.
func statusLabelsOf(t *testing.T, dir, id string) (closed bool, labels []string) {
	t.Helper()

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("gitbug.Open: %v", err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()

	snaps, err := r.Snapshots()
	if err != nil {
		t.Fatalf("Snapshots: %v", err)
	}
	for _, s := range snaps {
		if s.ID != id {
			continue
		}
		for _, label := range s.Labels {
			if strings.HasPrefix(label, task.StatusPrefix) {
				labels = append(labels, label)
			}
		}
		sort.Strings(labels)
		return s.Closed, labels
	}
	t.Fatalf("task %s is not in the repository", id)
	return false, nil
}

// createClosedWithLabel writes a closed task carrying one label, which is the
// state a task reaches by being closed while a status label was on it. app
// cannot make it — its own transitions clean the label up — so it is written
// through the storage layer directly.
func createClosedWithLabel(t *testing.T, dir, title, label string) string {
	t.Helper()

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("gitbug.Open: %v", err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()

	id, err := r.Create(title, "", []string{label})
	if err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
	if err := r.SetClosed(id, true); err != nil {
		t.Fatalf("SetClosed: %v", err)
	}
	return id
}

// commitCount is how many commits the entity's own ref carries, which is how
// many separate writes built it. internal/gitbug keeps its own copy: the ref
// layout is git-bug's, and a shared helper would put that knowledge in
// testrepo, which knows only about git.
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

func idsOf(ts []*task.Task) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.ID)
	}
	return out
}
