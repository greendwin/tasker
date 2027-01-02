//go:build windows

package gitbug

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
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

// holdNextLock opens the lock file at path as soon as there is one, as a virus
// scanner does, and keeps it open for d. caught is closed when it has the file,
// freed when it has let go.
func holdNextLock(path string, d time.Duration) (caught, freed chan struct{}) {
	caught, freed = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(freed)
		for {
			if f, err := os.Open(path); err == nil {
				close(caught)
				time.Sleep(d)
				f.Close()
				return
			}
		}
	}()
	return caught, freed
}

// A lock that stays refused for longer than a move waits is left behind. This
// process's next move has another new value, and must know that lock for its own.
func TestMoveDropsTheLockAnEarlierMoveLeft(t *testing.T) {
	for name, shared := range map[string]bool{"own commit": false, "shared commit": true} {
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
			move := b.move
			if shared {
				move = b.moveShared
			}
			lock := filepath.Join(dir, ".git", "refs", "tasker", "data.lock")
			caught, freed := holdNextLock(lock, 5*renameRetryWindow/2)
			for held := false; !held; {
				if err := move(bg, cs[1], cs[1]); !errors.Is(err, repository.ErrRefChanged) {
					t.Fatalf("move = %v, want ErrRefChanged", err)
				}
				select {
				case <-caught:
					held = true
				default:
				}
			}
			if _, err := os.Stat(lock); err != nil {
				t.Fatalf("data.lock: %v, want it left behind for this test", err)
			}
			if err := b.move(bg, cs[0], cs[2]); err != nil {
				t.Errorf("the next move: %v", err)
			}
			<-freed
			if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("data.lock after the moves: %v, want none", err)
			}
		})
	}
}

// A fast-forward leaves no lock behind either.
func TestMoveSharedLeavesNoLockBehind(t *testing.T) {
	b, dir := newBoardRef(t)
	tree := emptyTree(t, b)
	bg := context.Background()
	c, err := b.commit(bg, tree, "", "one", testWho)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.move(bg, "", c); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, ".git", "refs", "tasker", "data.lock")
	caught, freed := holdNextLock(lock, 200*time.Millisecond)
	for held := false; !held; {
		if err := b.moveShared(bg, "", c); !errors.Is(err, repository.ErrRefChanged) {
			t.Fatalf("moveShared = %v, want ErrRefChanged", err)
		}
		select {
		case <-caught:
			held = true
		default:
		}
	}
	<-freed
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("data.lock after the move: %v, want none", err)
	}
}

// A lock that the move never took stays, whatever it holds.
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
	for name, move := range map[string]func(context.Context, repository.Hash, repository.Hash) error{
		"move": b.move, "moveShared": b.moveShared,
	} {
		if err := os.WriteFile(lock, []byte(c2.String()+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := move(bg, c1, c2); err == nil {
			t.Errorf("%s = nil, want an error while another holds the lock", name)
		}
		if _, err := os.Stat(lock); err != nil {
			t.Errorf("%s: data.lock: %v, want it kept", name, err)
		}
		os.Remove(lock)
	}
}

// While another process moves the ref to a shared commit, a lock that holds that
// commit may be the other's, so moveShared leaves it alone.
func TestMoveSharedWaitsForAnother(t *testing.T) {
	dir := t.TempDir()
	bg := context.Background()
	release, alone := lockSharedMoves(bg, dir)
	if !alone {
		t.Fatal("the first lockSharedMoves is not alone")
	}
	soon, cancel := context.WithTimeout(bg, 50*time.Millisecond)
	defer cancel()
	if _, alone := lockSharedMoves(soon, dir); alone {
		t.Error("two are alone at once")
	}
	release()
	release, alone = lockSharedMoves(bg, dir)
	if !alone {
		t.Error("not alone after the release")
	}
	release()
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}

// The one ahead may wait long itself, while others take data.lock in turn.
func TestLockSharedMovesOutwaitsAMove(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	release, alone := lockSharedMoves(context.Background(), dir)
	if !alone {
		t.Fatal("the first lockSharedMoves is not alone")
	}
	time.AfterFunc(lockWaitWindow+time.Second, release)
	release, alone = lockSharedMoves(context.Background(), dir)
	defer release()
	if !alone {
		t.Error("gave up while the move ahead may still be waiting")
	}
}
