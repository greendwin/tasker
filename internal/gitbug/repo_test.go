package gitbug_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestSnapshotsRoundTrip(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	if snaps, _, err := r.Snapshots(); err != nil || len(snaps) != 0 {
		t.Fatalf("empty repo: got %d snapshots, err %v", len(snaps), err)
	}

	id, err := r.Create("Build authentication", "JWT, RS256.", nil)
	if err != nil {
		t.Fatal(err)
	}

	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 {
		t.Fatalf("got %d snapshots, want 1", len(snaps))
	}
	if snaps[0].ID != id {
		t.Errorf("id = %q, want %q", snaps[0].ID, id)
	}
	if snaps[0].Title != "Build authentication" {
		t.Errorf("title = %q", snaps[0].Title)
	}
	if snaps[0].Description != "JWT, RS256." {
		t.Errorf("description = %q", snaps[0].Description)
	}
	if snaps[0].Closed {
		t.Error("new bug should be open")
	}
	if len(snaps[0].Comments) != 0 {
		t.Errorf("create message must not appear as a comment: %v", snaps[0].Comments)
	}
}

// TestOpenTwiceConcurrently pins down what replaced ErrLocked: git-bug v0.12.0
// dropped its cache lock, so two handles on one repository coexist instead of
// one failing. An agent and a TUI side by side is now supported, not refused.
func TestOpenTwiceConcurrently(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	first, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()

	second, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("second Open while the first is open: %v", err)
	}
	defer second.Close()

	id, err := first.Create("Build authentication", "JWT, RS256.", nil)
	if err != nil {
		t.Fatal(err)
	}

	// The second handle loaded before the write, so it is not expected to see
	// it; a handle opened after the write must.
	third, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer third.Close()

	snaps, _, err := third.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 || snaps[0].ID != id {
		t.Fatalf("got %+v, want the task written by the first handle", snaps)
	}
}

// TestSnapshotLabelsAreInTheOrderTheyWereAdded pins down that a snapshot's
// labels arrive in the order the operation log added them, not in git-bug's
// own lexicographic order — which would put "aaa" first. That order is what
// lets the model resolve a reserved field set twice to the one set last.
func TestSnapshotLabelsAreInTheOrderTheyWereAdded(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	id, err := r.Create("Build authentication", "JWT, RS256.", []string{"t:ord:m"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetLabels(id, []string{"aaa"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.SetLabels(id, []string{"t:parent:" + id}, nil); err != nil {
		t.Fatal(err)
	}

	want := []string{"t:ord:m", "aaa", "t:parent:" + id}
	if got := snapshotOf(t, r, id).Labels; !slices.Equal(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
}

// TestARelabelledTaskOrdersByItsLatestAddition pins down that a label removed
// and added again sits where its latest addition put it: last. That is what
// makes "last wins" mean "most recently added" rather than "first seen".
func TestARelabelledTaskOrdersByItsLatestAddition(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	id, err := r.Create("Build authentication", "JWT, RS256.", []string{"aaa", "zzz"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetLabels(id, nil, []string{"aaa"}); err != nil {
		t.Fatal(err)
	}
	if err := r.SetLabels(id, []string{"aaa"}, nil); err != nil {
		t.Fatal(err)
	}

	want := []string{"zzz", "aaa"}
	if got := snapshotOf(t, r, id).Labels; !slices.Equal(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
}

func TestOpenFromNestedDirectory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := r.Create("Build authentication", "JWT, RS256.", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	nested := filepath.Join(dir, "deep", "nested", "dir")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	fromNested, err := gitbug.Open(nested)
	if err != nil {
		t.Fatal(err)
	}
	defer fromNested.Close()

	snaps, _, err := fromNested.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 || snaps[0].ID != id {
		t.Fatalf("from %s: got %+v, want the task created at the repository root", nested, snaps)
	}
}
