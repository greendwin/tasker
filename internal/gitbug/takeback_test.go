package gitbug_test

import (
	"slices"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

// TakeBack undoes the writes made since the mark, and nothing before it: the
// board ref is back where it was, and a cache follows it there, one opened
// afterwards and one that was watching all along.
func TestTakeBackUndoesTheWritesSinceTheMark(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	old, err := r.Create("old", "", []string{"t:alias:ab1"})
	if err != nil {
		t.Fatal(err)
	}
	watching, err := gitbug.OpenWatching(dir, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, watching)

	if err := r.Begin(); err != nil {
		t.Fatal(err)
	}
	if err := r.SetLabels(old, []string{"kept"}, nil); err != nil {
		t.Fatal(err)
	}
	want := tipOf(t, r)
	mark := r.Mark()
	if err := r.SetLabels(old, []string{"gone"}, nil); err != nil {
		t.Fatal(err)
	}
	made, err := r.Create("made", "", []string{"t:alias:cd2"})
	if err != nil {
		t.Fatal(err)
	}
	// The watcher has loaded what is taken back.
	waitFor(t, "the watcher to see the new task", func() bool { return holds(t, watching, made) })

	if ok, err := r.TakeBack(mark); err != nil || !ok {
		t.Fatalf("TakeBack = %v, %v; want done", ok, err)
	}
	if got := tipOf(t, r); got != want {
		t.Errorf("board tip = %s, want %s", got, want)
	}
	if _, err := r.End("", false); err != nil {
		t.Fatal(err)
	}
	closeRepo(t, r)

	fresh, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, fresh)
	check := func(r *gitbug.Repo) bool {
		snaps, unreadable, err := r.Snapshots()
		if err != nil {
			t.Fatal(err)
		}
		return len(snaps) == 1 && len(unreadable) == 0 &&
			slices.Contains(snaps[0].Labels, "kept") && !slices.Contains(snaps[0].Labels, "gone")
	}
	if !check(fresh) {
		snaps, unreadable, _ := fresh.Snapshots()
		t.Errorf("opened after: %+v, unreadable %+v; want the old task alone, without #gone", snaps, unreadable)
	}
	waitFor(t, "the watcher to follow the board back", func() bool { return check(watching) })

	// The board takes writes again.
	if err := fresh.SetLabels(old, []string{"again"}, nil); err != nil {
		t.Errorf("SetLabels after TakeBack: %v", err)
	}
}

// With another process's write among or after them, the writes stay.
func TestTakeBackKeepsWritesAnotherProcessWroteOn(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)
	if _, err := r.Create("old", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := r.Begin(); err != nil {
		t.Fatal(err)
	}
	mark := r.Mark()
	theirs := func(title string) {
		other, err := gitbug.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer closeRepo(t, other)
		if _, err := other.Create(title, "", nil); err != nil {
			t.Fatal(err)
		}
	}
	mine := func(title string) {
		if _, err := r.Create(title, "", nil); err != nil {
			t.Fatal(err)
		}
	}
	refuses := func(when string) {
		t.Helper()
		before := tipOf(t, r)
		if ok, err := r.TakeBack(mark); ok || err != nil {
			t.Errorf("%s: TakeBack = %v, %v; want refused with no error", when, ok, err)
		}
		if got := tipOf(t, r); got != before {
			t.Errorf("%s: the board moved", when)
		}
	}

	mine("mine 1")
	theirs("theirs on top")
	refuses("theirs last")
	mine("mine 2")
	refuses("theirs in between")
	if _, err := r.End("", false); err != nil {
		t.Fatal(err)
	}
}

func tipOf(t *testing.T, r *gitbug.Repo) string {
	t.Helper()
	tip, err := r.BoardTip()
	if err != nil {
		t.Fatal(err)
	}
	return tip
}

func holds(t *testing.T, r *gitbug.Repo, id string) bool {
	t.Helper()
	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range snaps {
		if s.ID == id {
			return true
		}
	}
	return false
}

// waitFor polls until ok, for what follows the board only eventually.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
