package gitbug

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// wantUnsynced checks what dir has not sent to origin.
func wantUnsynced(t *testing.T, dir string, never bool, ids ...string) {
	t.Helper()
	got, err := Unsynced(dir, "")
	if err != nil {
		t.Fatalf("Unsynced: %v", err)
	}
	slices.Sort(ids)
	if got.Remote != "origin" || got.Never != never || !slices.Equal(got.IDs, ids) {
		t.Errorf("Unsynced = %+v, want never %v and %v", got, never, ids)
	}
}

func TestUnsyncedFollowsTheBoard(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	wantUnsynced(t, a, true)
	first, second := writeTask(t, a, "A"), writeTask(t, a, "B")
	wantUnsynced(t, a, true, first, second)
	syncOK(t, a)
	wantUnsynced(t, a, false)
	editTask(t, a, second, "B2")
	wantUnsynced(t, a, false, second)
}

func TestUnsyncedLeavesOutWhatWasReceived(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	id := writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	editTask(t, b, id, "A2")
	syncOK(t, b)
	syncOK(t, a)
	wantUnsynced(t, a, false)
}

func TestUnsyncedDoesNotReachTheRemote(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	id := writeTask(t, a, "B")
	if err := os.Rename(remote, remote+"-moved"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(remote+"-moved", remote) })
	before := refsUnder(t, a, "refs/")
	wantUnsynced(t, a, false, id)
	if after := refsUnder(t, a, "refs/"); after != before {
		t.Errorf("refs changed:\nbefore %s\nafter  %s", before, after)
	}
}

func TestUnsyncedNeedsARemote(t *testing.T) {
	t.Parallel()

	if _, err := Unsynced(testrepo.New(t), ""); !errors.Is(err, ErrNoRemote) {
		t.Errorf("err = %v, want ErrNoRemote", err)
	}
}
