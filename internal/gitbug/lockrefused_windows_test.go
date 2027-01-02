//go:build windows

package gitbug

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"golang.org/x/sys/windows"
)

// leaveDeletePending makes the file at path and removes it the way older
// Windows does, while somebody has it open: until release is called the name is
// taken and every access to it is denied.
func leaveDeletePending(t *testing.T, path string) (release func()) {
	t.Helper()
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	open := func(access uint32) windows.Handle {
		h, err := windows.CreateFile(name, access,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	reader, remover := open(windows.GENERIC_READ), open(windows.DELETE)
	remove := byte(1) // FILE_DISPOSITION_INFO
	err = windows.SetFileInformationByHandle(remover, windows.FileDispositionInfo, &remove, uint32(unsafe.Sizeof(remove)))
	_ = windows.CloseHandle(remover)
	if err != nil {
		_ = windows.CloseHandle(reader)
		t.Fatal(err)
	}
	if _, err := os.Open(path); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		_ = windows.CloseHandle(reader)
		t.Fatalf("opening the removed lock: %v, want access denied", err)
	}
	return func() { _ = windows.CloseHandle(reader) }
}

// Where there are no hard links UpdateRef makes the lock file itself, and is
// denied while an old one is being deleted. The tests run on NTFS, which has
// them, so beforeUpdate makes the file the same way first.
func TestMoveWaitsForALockBeingDeleted(t *testing.T) {
	t.Parallel()
	b, dir := newBoardRef(t)
	lock := filepath.Join(dir, ".git", "refs", "tasker", "data.lock")
	bg := context.Background()
	tree := emptyTree(t, b)
	var cs [2]repository.Hash
	for i, msg := range []string{"one", "two"} {
		c, err := b.commit(bg, tree, "", msg, testWho)
		if err != nil {
			t.Fatal(err)
		}
		cs[i] = c
	}
	if err := b.move(bg, "", cs[0]); err != nil {
		t.Fatal(err)
	}

	refused := 0
	b.beforeUpdate = func() error {
		f, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err != nil {
			refused++
			return err
		}
		f.Close()
		return os.Remove(lock)
	}

	release := leaveDeletePending(t, lock)
	released := make(chan struct{})
	go func() {
		defer close(released)
		time.Sleep(200 * time.Millisecond)
		release()
	}()
	err := b.move(bg, cs[0], cs[1])
	<-released
	if err != nil {
		t.Fatalf("move beside a lock being deleted: %v", err)
	}
	if refused == 0 {
		t.Error("the lock was never refused")
	}
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("data.lock after the move: %v, want none", err)
	}

	// One that stays is given up on, with its own error, and is not taken for a
	// lock this process left behind.
	release = leaveDeletePending(t, lock)
	defer release()
	start := time.Now()
	err = b.move(bg, cs[1], cs[0])
	if !lockRefused(err) {
		t.Errorf("move beside a lock that stays: %v, want access denied", err)
	}
	// The window is a second; the rest is slack for a loaded machine.
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("gave up after %v, want under 30s", d)
	}
	leftLocks.mu.Lock()
	defer leftLocks.mu.Unlock()
	if len(leftLocks.m[lock]) > 0 {
		t.Error("the lock is remembered as this process's own")
	}
}

// A removed lock that somebody keeps open cannot be removed by hand, so the
// error must not ask for that. This waits for lockWaitMost: a lock that comes
// free later than others' locks do is still worth the wait.
func TestMoveNamesALockThatStaysBeingDeleted(t *testing.T) {
	t.Parallel()
	b, dir := newBoardRef(t)
	lock := filepath.Join(dir, ".git", "refs", "tasker", "data.lock")
	bg := context.Background()
	tree := emptyTree(t, b)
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

	release := leaveDeletePending(t, lock)
	defer release()
	began := time.Now()
	err = b.move(bg, c1, c2)
	if err == nil {
		t.Fatal("move = nil, want an error while the lock is being deleted")
	}
	if took := time.Since(began); took < lockWaitMost {
		t.Errorf("gave up after %v, want at least %v", took, lockWaitMost)
	}
	if got := err.Error(); !strings.Contains(got, "another program still has it open") || strings.Contains(got, "remove it") {
		t.Errorf("move = %q, want it to name the program that has the lock open, and not to ask to remove the lock", got)
	}
}
