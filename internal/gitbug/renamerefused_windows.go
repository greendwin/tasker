//go:build windows

package gitbug

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"golang.org/x/sys/windows"
)

// renameRefused reports whether err is a rename Windows refused because
// another process has the target open: reading the ref holds it without
// FILE_SHARE_DELETE, so the rename over it fails until the reader closes it.
func renameRefused(err error) bool {
	le, ok := errors.AsType[*os.LinkError](err)
	if !ok {
		return false
	}
	return errors.Is(le.Err, windows.ERROR_ACCESS_DENIED) || errors.Is(le.Err, windows.ERROR_SHARING_VIOLATION)
}

// lockRefused reports whether err is a ref lock file Windows did not let
// UpdateRef make. A lock that was removed while somebody had it open can stay
// until they close it, and making one in its place is denied until then, as it
// is in a folder one may not write to. That is so on a volume without hard
// links; with them UpdateRef finds that the lock exists (see lockHeld).
func lockRefused(err error) bool {
	pe, ok := errors.AsType[*os.PathError](err)
	return ok && pe.Op == "open" && strings.HasSuffix(pe.Path, ".lock") && errors.Is(pe.Err, windows.ERROR_ACCESS_DENIED)
}

// beingDeleted reports whether err is what reading a lock file gives that was
// removed while somebody has it open: it exists, but nobody can open it, or
// remove it, until they close it.
func beingDeleted(err error) bool { return errors.Is(err, windows.ERROR_ACCESS_DENIED) }

// dropOwnLock removes the ref lock file at path if it is one this process left
// there while moving the ref to next, a commit no other process moves the ref
// to meanwhile: the lock holds the new value. The error is that the file is still there, or may be.
func dropOwnLock(path string, next repository.Hash) error {
	held, err := readShared(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(held) != next.String() {
		return nil
	}
	return os.Remove(path)
}

// readShared reads the file at path without keeping its owner from renaming or
// removing it meanwhile, as os.ReadFile would.
func readShared(path string) (string, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	data, err := io.ReadAll(f)
	return string(data), err
}

// lockSharedMoves keeps every other moveShared in gitDir waiting until release
// is called. The lock is a file open to this process alone, which Windows
// deletes when it is closed, so a crash leaves nothing behind. alone is false
// if another had it for longer than a move waits, or it cannot be made.
func lockSharedMoves(ctx context.Context, gitDir string) (release func(), alone bool) {
	none := func() {}
	name, err := windows.UTF16PtrFromString(filepath.Join(gitDir, "tasker-move.lock"))
	if err != nil {
		return none, false
	}
	for giveUp := time.Now().Add(lockWaitMost + lockWaitWindow); ; {
		h, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, nil,
			windows.CREATE_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
		if err == nil {
			return func() { _ = windows.CloseHandle(h) }, true
		}
		// A file on its way to be deleted reads as access denied.
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
			time.Now().After(giveUp) {
			return none, false
		}
		select {
		case <-ctx.Done():
			return none, false // the move itself reports it
		case <-time.After(renameRetryPause):
		}
	}
}
