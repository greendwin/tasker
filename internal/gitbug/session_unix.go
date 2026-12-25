//go:build unix

package gitbug

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// psCommand lists the processes for descendants. A variable for tests.
var psCommand = "ps"

// psTimeout bounds one listing of the processes: a cancel must stay quick.
const psTimeout = 500 * time.Millisecond

// runNet runs a network git command so that cancelling it ends what it
// started too, such as ssh, which outlives a killed git. With alone it runs
// in a session of its own, away from the terminal. Otherwise it keeps the
// terminal, for git and ssh to ask on, and only a cancel looks for its
// children.
func runNet(cmd *exec.Cmd, alone bool) error {
	if alone {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Cancel = func() error {
			// The session's first process leads its process group too.
			return cancelled(syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL))
		}
		return cmd.Run()
	}
	cmd.Cancel = func() error {
		// Listed first: a dead git's children no longer name it. SIGTERM
		// lets git and ssh turn the terminal's echo back on; git is killed
		// after cmd.WaitDelay if it does not end.
		children := descendants(cmd.Process.Pid)
		err := cmd.Process.Signal(syscall.SIGTERM)
		for _, pid := range children {
			_ = syscall.Kill(pid, syscall.SIGTERM)
		}
		return err
	}
	return cmd.Run()
}

// cancelled is the error of a cancel that signalled a process group.
func cancelled(err error) error {
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

// descendants is every process pid started, directly or not, that still has
// a parent among them; nil when they cannot be listed.
func descendants(pid int) []int {
	ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
	defer cancel()
	// Two -o: FreeBSD takes all after the first "=" as one header.
	ps := exec.CommandContext(ctx, psCommand, "-A", "-o", "pid=", "-o", "ppid=")
	ps.WaitDelay = 100 * time.Millisecond
	ownGroup(ps)
	out, err := ps.Output()
	if err != nil {
		return nil
	}
	return descendantsIn(string(out), pid)
}

// descendantsIn reads descendants from ps's "pid ppid" lines.
func descendantsIn(ps string, pid int) []int {
	children := map[int][]int{}
	for _, line := range strings.Split(ps, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		child, err1 := strconv.Atoi(f[0])
		parent, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil && child > 1 {
			children[parent] = append(children[parent], child)
		}
	}
	var out []int
	seen := map[int]bool{pid: true}
	for queue := []int{pid}; len(queue) > 0; queue = queue[1:] {
		for _, c := range children[queue[0]] {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
				queue = append(queue, c)
			}
		}
	}
	return out
}

// ownGroup keeps the terminal's Ctrl+C from reaching cmd: only tasker
// decides what an interrupt cuts off.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
