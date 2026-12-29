package gitbug_test

import (
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestOpenHasNoChangeSignal(t *testing.T) {
	t.Parallel()

	r, err := gitbug.Open(testrepo.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.Changed() != nil {
		t.Error("Changed() on a Repo from Open is not nil")
	}
}

func openWatching(t *testing.T, dir string) *gitbug.Repo {
	t.Helper()
	w, err := gitbug.OpenWatching(dir, 100*time.Millisecond)
	if err != nil {
		t.Fatalf("OpenWatching: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func waitChanged(t *testing.T, w *gitbug.Repo) {
	t.Helper()
	select {
	case <-w.Changed():
	case <-time.After(10 * time.Second):
		t.Fatal("no change signalled")
	}
}

func titles(t *testing.T, r *gitbug.Repo) map[string]bool {
	t.Helper()
	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, s := range snaps {
		out[s.Title] = true
	}
	return out
}

func TestOpenWatchingSignalsAWriteFromAnotherHandle(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	w := openWatching(t, dir)

	other, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("second Open while watching: %v", err)
	}
	if _, err := other.Create("written elsewhere", "", nil); err != nil {
		t.Fatalf("Create through the second handle: %v", err)
	}
	_ = other.Close()

	waitChanged(t, w)
	// The observer is called once the change is visible in the cache.
	if !titles(t, w)["written elsewhere"] {
		t.Fatal("signalled before the write was visible")
	}
}

func TestChangedCoalescesABurst(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	w := openWatching(t, dir)

	other, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for _, title := range []string{"one", "two", "three", "four", "five"} {
			if _, err := other.Create(title, "", nil); err != nil {
				done <- err
				return
			}
		}
		done <- other.Close()
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Minute): // five writes can take over 10 seconds on a loaded machine
		t.Fatal("writes blocked while nothing read Changed()")
	}

	// The first signal may be for an early write: later ones coalesce into
	// the buffered one, so poll for the rest rather than expect them at once.
	waitChanged(t, w)
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := titles(t, w)
		if got["one"] && got["two"] && got["three"] && got["four"] && got["five"] {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("watching handle holds %v, want all five", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
