//go:build unix

package gitbug

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// ownSession starts cmd in a session of its own, away from the terminal, and
// makes cancelling it kill everything it started.
func ownSession(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		// The session's first process leads its process group too.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
