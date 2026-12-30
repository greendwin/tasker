package gitbug

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

func openBulk(t *testing.T, dir string) *Repo {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func createTasks(t *testing.T, r *Repo, n int) []string {
	t.Helper()
	ids := make([]string, n)
	for i := range ids {
		var err error
		if ids[i], err = r.Create(fmt.Sprintf("task %d", i), "", []string{"old"}); err != nil {
			t.Fatal(err)
		}
	}
	return ids
}

func bulkLabels(t *testing.T, r *Repo) map[string][]string {
	t.Helper()
	snaps, unreadable, err := r.Snapshots()
	if err != nil || len(unreadable) > 0 {
		t.Fatal(unreadable, err)
	}
	labels := map[string][]string{}
	for _, s := range snaps {
		labels[s.ID] = s.Labels
	}
	return labels
}

func TestChangeManyIsOneBoardCommit(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openBulk(t, dir)
	ids := createTasks(t, r, 4)
	before, _ := r.BoardTip()
	err := r.ChangeMany([]Change{
		{ID: ids[0], Add: []string{"new"}, Remove: []string{"old"}},
		{ID: ids[1], Add: []string{"new", "old"}},
		{ID: ids[2], Add: []string{"old"}, Remove: []string{"never"}}, // changes nothing
		{ID: ids[3]},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := runGit(t, dir, "log", "--format=%s", before+"..refs/tasker/data")
	if want := "tasker: 2 bugs"; got != want {
		t.Errorf("board commits %q, want %q", got, want)
	}
	for i, want := range []int{2, 2, 1, 1} {
		if n, err := r.OperationCount(ids[i]); err != nil || n != want+1 { // the create writes two
			t.Errorf("task %d has %d operations, %v; want %d", i, n, err, want+1)
		}
	}
	want := [][]string{{"new"}, {"old", "new"}, {"old"}, {"old"}}
	// The Repo that wrote, and one opened after it.
	for _, reader := range []*Repo{r, openBulk(t, dir)} {
		labels := bulkLabels(t, reader)
		for i, id := range ids {
			if !slices.Equal(labels[id], want[i]) {
				t.Errorf("task %d has %v, want %v", i, labels[id], want[i])
			}
		}
	}
	// The cache's copies are behind now; a write through them still lands.
	if err := r.SetLabels(ids[0], []string{"later"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := bulkLabels(t, r)[ids[0]]; !slices.Equal(got, []string{"new", "later"}) {
		t.Errorf("after a later write: %v", got)
	}
}

func TestChangeManyWritesNothingForNoChange(t *testing.T) {
	t.Parallel()

	r := openBulk(t, testrepo.New(t))
	ids := createTasks(t, r, 2)
	before, _ := r.BoardTip()
	var changes []Change
	for _, id := range ids {
		changes = append(changes, Change{ID: id, Add: []string{"old"}})
	}
	if err := r.ChangeMany(changes); err != nil {
		t.Fatal(err)
	}
	if after, _ := r.BoardTip(); after != before {
		t.Error("the board moved")
	}
}

func TestChangeManyLandsWholeOrNotAtAll(t *testing.T) {
	t.Parallel()

	r := openBulk(t, testrepo.New(t))
	ids := createTasks(t, r, 2)
	before, _ := r.BoardTip()
	err := r.ChangeMany([]Change{
		{ID: ids[0], Add: []string{"new"}},
		{ID: "0123456789012345678901234567890123456789012345678901234567890123", Add: []string{"new"}},
	})
	if !errors.Is(err, errVanished) {
		t.Errorf("got %v, want errVanished", err)
	}
	if after, _ := r.BoardTip(); after != before {
		t.Error("the board moved")
	}
}

// Another process that writes one of the tasks meanwhile keeps its write, and
// the change lands on top of it. Not parallel: it sets duringMove.
func TestChangeManyLandsOnAnotherWriter(t *testing.T) {
	dir := testrepo.New(t)
	r, other := openBulk(t, dir), openBulk(t, dir)
	ids := createTasks(t, r, 3)
	raced := false
	SetDuringMoveForTest(t, func() {
		if raced {
			return
		}
		raced = true
		if err := other.SetLabels(ids[1], []string{"theirs"}, []string{"old"}); err != nil {
			t.Error(err)
		}
	})
	var changes []Change
	for _, id := range ids {
		changes = append(changes, Change{ID: id, Add: []string{"new"}, Remove: []string{"old"}})
	}
	if err := r.ChangeMany(changes); err != nil {
		t.Fatal(err)
	}
	labels := bulkLabels(t, r)
	for i, want := range [][]string{{"new"}, {"theirs", "new"}, {"new"}} {
		if !slices.Equal(labels[ids[i]], want) {
			t.Errorf("task %d has %v, want %v", i, labels[ids[i]], want)
		}
	}
	if !raced {
		t.Error("nothing raced the write")
	}
}

func TestChangeManyClosesAndReopens(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openBulk(t, dir)
	ids := createTasks(t, r, 3)
	if err := r.SetClosed(ids[1], true); err != nil {
		t.Fatal(err)
	}
	before, _ := r.BoardTip()
	err := r.ChangeMany([]Change{
		{ID: ids[0], Add: []string{"new"}, Close: true},
		{ID: ids[1], Reopen: true},
		{ID: ids[2], Reopen: true}, // is open
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, dir, "rev-list", "--count", before+"..refs/tasker/data"); got != "1" {
		t.Errorf("%s board commits, want 1", got)
	}
	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range snaps {
		if s.Closed != (s.ID == ids[0]) {
			t.Errorf("task %s closed=%v", s.ID, s.Closed)
		}
	}
	if got := bulkLabels(t, r)[ids[0]]; !slices.Equal(got, []string{"old", "new"}) {
		t.Errorf("labels of the closed task: %v", got)
	}
	if n, err := r.OperationCount(ids[2]); err != nil || n != 2 {
		t.Errorf("the open task has %d operations, %v; want the 2 of its creation", n, err)
	}
}
