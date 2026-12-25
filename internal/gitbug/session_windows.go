package gitbug

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// runNet runs a network git command in a Job Object, so that cancelling it
// ends everything it started: ssh or git-remote-https, which outlive a killed
// git. What git leaves running after a command that was not cancelled, such
// as a background gc, is left alone. A child git started before it was put in
// the job would escape; that takes git longer than the assignment. alone is
// for Unix only.
func runNet(cmd *exec.Cmd, alone bool) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return cmd.Run() // cancelling then ends git alone
	}
	defer func() { _ = windows.CloseHandle(job) }()
	cmd.Cancel = func() error {
		_ = windows.TerminateJobObject(job, 1)
		return cmd.Process.Kill() // in case it never got into the job
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.WithHandle(func(h uintptr) {
		_ = windows.AssignProcessToJobObject(job, windows.Handle(h))
	})
	return cmd.Wait()
}

// ownGroup keeps the console's Ctrl+C from reaching cmd: only tasker
// decides what an interrupt cuts off.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}
