//go:build windows

package gitbug

import (
	"errors"
	"io"
	"os"
	"strings"

	"github.com/git-bug/git-bug/repository"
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

// dropOwnLock removes the ref lock file at path if it is one this process left
// there while moving the ref to next, a commit no other process moves the ref
// to: the lock holds the new value. The error is that the file is still there, or may be.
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
