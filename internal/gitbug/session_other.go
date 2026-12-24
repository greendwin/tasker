//go:build !unix

package gitbug

import "os/exec"

// ownSession does nothing here: sessions and process groups are Unix's.
func ownSession(*exec.Cmd) {}
