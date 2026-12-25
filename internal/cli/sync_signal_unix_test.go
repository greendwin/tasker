//go:build unix

package cli

import (
	"bytes"
	"syscall"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/testrepo"
)

// signalSync runs sync with the real signal listener while sync itself is
// replaced by body, and returns the exit code and stderr.
func signalSync(t *testing.T, body func(o gitbug.SyncOptions) error) (int, string) {
	t.Helper()
	prev := syncBoard
	syncBoard = func(_ string, o gitbug.SyncOptions) (gitbug.SyncResult, error) {
		return gitbug.SyncResult{Remote: "origin"}, body(o)
	}
	t.Cleanup(func() { syncBoard = prev })
	e, _ := testEnv(testrepo.New(t), nil)
	code := runEnv(e, []string{"sync"}, nil)
	return code, e.stderr.(*bytes.Buffer).String()
}

// interruptAndWait sends this process a real SIGINT and waits for it to
// cancel the sync.
func interruptAndWait(t *testing.T, o gitbug.SyncOptions) {
	t.Helper()
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case <-o.Context.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("SIGINT did not cancel the sync")
	}
}

func TestSyncStopsOnARealSignal(t *testing.T) {
	code, stderr := signalSync(t, func(o gitbug.SyncOptions) error {
		interruptAndWait(t, o)
		return gitbug.ErrSyncInterrupted
	})
	if code != 130 || stderr != "tasker: interrupted\n" {
		t.Errorf("exit %d, stderr %q; want 130 and the interrupt", code, stderr)
	}
}

// A signal during a held write reaches the listener too: the write finishes,
// the hold does not end the process, and sync says it was interrupted.
func TestSyncStopsOnARealSignalDuringAHold(t *testing.T) {
	finished := false
	code, stderr := signalSync(t, func(o gitbug.SyncOptions) error {
		func() {
			defer interrupt.Hold()()
			interruptAndWait(t, o)
			finished = true
		}()
		return gitbug.ErrSyncInterrupted
	})
	if !finished || code != 130 || stderr != "tasker: interrupted\n" {
		t.Errorf("finished %v, exit %d, stderr %q; want the write done, 130 and the interrupt", finished, code, stderr)
	}
}

// The signal comes while the sync's last write is held and the sync succeeds.
func TestSyncFinishedDespiteARealSignal(t *testing.T) {
	code, stderr := signalSync(t, func(o gitbug.SyncOptions) error {
		defer interrupt.Hold()()
		interruptAndWait(t, o)
		return nil
	})
	if code != 130 || stderr != "tasker: interrupted after the sync finished\n" {
		t.Errorf("exit %d, stderr %q; want 130 after the finished sync", code, stderr)
	}
}
