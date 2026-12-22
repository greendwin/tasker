//go:build windows

package gitbug

import (
	"errors"
	"os"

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
