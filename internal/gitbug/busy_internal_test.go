package gitbug

import (
	"errors"
	"testing"
	"time"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/testrepo"
)

var errBusy = errors.New("constraint failed: database is locked (5) (SQLITE_BUSY)")

// stubNewCache replaces the cache open with fail for the test, counting the
// calls and shortening the backoff.
func stubNewCache(t *testing.T, fail func(call int) error) *int {
	t.Helper()
	realOpen, realDelay := newCache, busyDelay
	t.Cleanup(func() { newCache, busyDelay = realOpen, realDelay })
	busyDelay = time.Millisecond
	calls := 0
	newCache = func(r repository.Repo, c repository.ChangeSource) (*cache.RepoCache, error) {
		calls++
		if err := fail(calls); err != nil {
			return nil, err
		}
		return realOpen(r, c)
	}
	return &calls
}

func TestOpenRetriesOnBusy(t *testing.T) {
	dir := testrepo.New(t)
	calls := stubNewCache(t, func(call int) error {
		if call <= 2 {
			return errBusy
		}
		return nil
	})

	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if *calls != 3 {
		t.Errorf("cache opened %d times, want 3", *calls)
	}
}

func TestOpenGivesUpOnPersistentBusy(t *testing.T) {
	dir := testrepo.New(t)
	calls := stubNewCache(t, func(int) error { return errBusy })

	start := time.Now()
	_, err := Open(dir)
	if !errors.Is(err, errBusy) {
		t.Fatalf("Open error = %v, want the busy error", err)
	}
	if *calls != busyRetries+1 {
		t.Errorf("cache opened %d times, want %d", *calls, busyRetries+1)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("Open took %v with a 1ms backoff", d)
	}
}

func TestOpenDoesNotRetryOtherErrors(t *testing.T) {
	dir := testrepo.New(t)
	other := errors.New("something else")
	calls := stubNewCache(t, func(int) error { return other })

	if _, err := Open(dir); !errors.Is(err, other) {
		t.Fatalf("Open error = %v, want %v", err, other)
	}
	if *calls != 1 {
		t.Errorf("cache opened %d times, want 1", *calls)
	}
}
