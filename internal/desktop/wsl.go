package desktop

import (
	"os"
	"strings"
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
