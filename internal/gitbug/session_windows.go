package gitbug

import (
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// runNet runs a network git command in a Job Object, so that cancelling it,
// or tasker's own death, ends everything it started: ssh or git-remote-https,
// which outlive a killed git. What git leaves running after a command that was
// not cancelled, such as a background gc, is left alone. A child git started
// before it was put in the job would escape; that takes git longer than the
// assignment. alone and ps are for Unix only.
func runNet(cmd *exec.Cmd, alone bool, ps string) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return cmd.Run() // cancelling then ends git alone
	}
	// Windows closes the handle when tasker dies, however that happens, and
	// this limit then ends the job. It is off again before tasker closes the
	// handle itself; if it cannot be turned off, the handle stays open until
	// tasker exits.
	_ = setKillOnClose(job, true)
	defer func() {
		if setKillOnClose(job, false) == nil {
			_ = windows.CloseHandle(job)
		}
	}()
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

// setKillOnClose sets whether closing the last handle to job ends the
// processes in it.
func setKillOnClose(job windows.Handle, on bool) error {
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if on {
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	}
	var pin runtime.Pinner // the call takes info as a plain number
	pin.Pin(&info)
	defer pin.Unpin()
	_, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	return err
}

// ownGroup keeps the console's Ctrl+C from reaching cmd: only tasker
// decides what an interrupt cuts off.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}
