package desktop

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/greendwin/tasker/internal/render"
)

// osRelease is where Linux names its kernel.
const osRelease = "/proc/sys/kernel/osrelease"

// isWSL reports whether this is Linux under Windows Subsystem for Linux, where
// the clipboard to read is Windows's, not the Linux one. osrelease is the file
// to tell it by.
func isWSL(osrelease string) bool {
	b, err := os.ReadFile(osrelease)
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// linuxPath is how this WSL names a file of Windows, or one of its own that
// Windows names. path must be a full one.
func (h host) linuxPath(ctx context.Context, path string) (string, error) {
	out, exit, err := h.run(ctx, "wslpath", "-u", path)
	if err != nil {
		return "", fmt.Errorf("tasker: %s: %w", render.StripControl(path), err)
	}
	linux := strings.TrimSuffix(string(out), "\n")
	if exit != 0 || !strings.HasPrefix(linux, "/") {
		return "", fmt.Errorf("tasker: WSL has no path to %s", render.StripControl(path))
	}
	return linux, nil
}
