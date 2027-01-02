package gitbug

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/cache"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"modernc.org/sqlite"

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

// The typed branch of isBusy, on the error the driver itself returns: a
// second connection asks for a write lock the first one holds.
func TestIsBusyOnTheDriversError(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "x.db")
	connect := func() *sql.Conn {
		db, err := sql.Open("sqlite", file)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	first, second := connect(), connect()
	if _, err := first.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	_, err := second.ExecContext(ctx, "BEGIN IMMEDIATE")
	var typed *sqlite.Error
	if !errors.As(err, &typed) {
		t.Fatalf("err = %T %v, want a *sqlite.Error", err, err)
	}
	if !isBusy(err) {
		t.Errorf("isBusy(%v) = false", err)
	}
	_, err = second.ExecContext(ctx, "not sql")
	if !errors.As(err, &typed) || isBusy(err) {
		t.Errorf("isBusy(%v) = true, want false for another SQLite error", err)
	}
}
