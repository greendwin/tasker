package desktop

import (
	"os"
	"strings"
)

// isWSL reports whether this is Linux under Windows Subsystem for Linux, where
// the clipboard to read is Windows's, not the Linux one.
func isWSL() bool {
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}
