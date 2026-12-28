//go:build windows

package gitbug

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/git-bug/git-bug/repository"
)

// A move cancelled while it waits out a refused rename reports the
// cancellation, not the rename's error.
func TestMoveCancelledDuringRenameRetryReturnsCtxErr(t *testing.T) {
	b, dir := newBoardRef(t)
	tree := emptyTree(t, b)
	bg := context.Background()
	c1, err := b.commit(bg, tree, "", "one", testWho)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := b.commit(bg, tree, c1, "two", testWho)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.move(bg, "", c1); err != nil {
		t.Fatal(err)
	}

	ref := filepath.Join(dir, ".git", "refs", "tasker", "data")
	if err := os.Chmod(ref, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ref, 0o644) })

	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	onRenameRefused = cancel // serial: a package-level seam
	t.Cleanup(func() { onRenameRefused = nil })

	if err := b.move(ctx, c1, c2); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}

// Windows also refuses to remove or rename a lock file that another process,
// such as a virus scanner, has open. A move must not leave its own behind:
// every later write would fail on it.
func TestMoveLeavesNoLockBehind(t *testing.T) {
	for name, stale := range map[string]bool{"renaming": false, "the ref has changed": true} {
		t.Run(name, func(t *testing.T) {
			b, dir := newBoardRef(t)
			tree := emptyTree(t, b)
			bg := context.Background()
			var cs [3]repository.Hash
			for i, msg := range []string{"one", "two", "three"} {
				c, err := b.commit(bg, tree, "", msg, testWho)
				if err != nil {
					t.Fatal(err)
				}
				cs[i] = c
			}
			if err := b.move(bg, "", cs[0]); err != nil {
				t.Fatal(err)
			}

			lock := filepath.Join(dir, ".git", "refs", "tasker", "data.lock")
			caught, freed := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(freed)
				for {
					if f, err := os.Open(lock); err == nil {
						close(caught)
						time.Sleep(200 * time.Millisecond)
						f.Close()
						return
					}
				}
			}()

			// Moves until the scanner has caught a lock.
			at := cs[0]
			for held := false; !held; {
				old, next := at, cs[1]
				if at == next {
					next = cs[2]
				}
				if stale {
					old = cs[2]
				}
				err := b.move(bg, old, next)
				if stale && !errors.Is(err, repository.ErrRefChanged) || !stale && err != nil {
					t.Errorf("move: %v", err)
				}
				if err == nil {
					at = next
				}
				select {
				case <-caught:
					held = true
				default:
				}
			}
			<-freed
			if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("data.lock after the moves: %v, want none", err)
			}
		})
	}
}

// Two syncs can move the ref to the same commit, so what a lock holds does not
// say whose it is: one the move never took stays, and so does any with the
// new value after a move to a commit others have.
func TestMoveKeepsAnothersLock(t *testing.T) {
	b, dir := newBoardRef(t)
	tree := emptyTree(t, b)
	bg := context.Background()
	c1, err := b.commit(bg, tree, "", "one", testWho)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := b.commit(bg, tree, c1, "two", testWho)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.move(bg, "", c1); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, ".git", "refs", "tasker", "data.lock")
	theirs := func() {
		if err := os.WriteFile(lock, []byte(c2.String()+"\n"), 0o666); err != nil {
			t.Error(err)
		}
	}
	kept := func(what string) {
		t.Helper()
		if _, err := os.Stat(lock); err != nil {
			t.Errorf("%s: data.lock: %v, want it kept", what, err)
		}
		os.Remove(lock)
	}

	theirs()
	if err := b.move(bg, c1, c2); err == nil {
		t.Error("move = nil, want an error while another holds the lock")
	}
	kept("a move that never had the lock")

	// One that says c2 is there after a try that did have the lock.
	caught, freed := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(freed)
		for {
			if f, err := os.Open(lock); err == nil {
				close(caught)
				// A move of its own would wait this out, which is shorter than
				// renameRetryWindow. A busy machine needs it to be long: once the
				// file is closed, the move may still get to remove its lock.
				time.Sleep(renameRetryWindow * 6 / 10)
				f.Close()
				return
			}
		}
	}()
	for held := false; !held; {
		if err := b.moveShared(bg, c2, c2); !errors.Is(err, repository.ErrRefChanged) {
			t.Errorf("moveShared = %v, want ErrRefChanged", err)
		}
		select {
		case <-caught:
			held = true
		default:
		}
	}
	<-freed
	kept("a move to a shared commit")
}
