package gitbug

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// startsPing is a PowerShell script that starts a ping running for a minute,
// as git starts ssh, and writes its process id to pidFile.
func startsPing(pidFile string) string {
	return `$p = Start-Process -PassThru -WindowStyle Hidden ping -ArgumentList '-n','60','127.0.0.1'; ` +
		`Set-Content -Path '` + pidFile + `.tmp' -Value $p.Id; Move-Item '` + pidFile + `.tmp' '` + pidFile + `'`
}

// openPing waits for the ping of startsPing and opens it. The test's end stops
// the ping if it still runs. The wait is long because on a loaded CI runner 30
// seconds were not enough for PowerShell to start it.
func openPing(t *testing.T, pidFile string) windows.Handle {
	t.Helper()
	pid := 0
	for end := time.Now().Add(2 * time.Minute); pid == 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if pid == 0 {
		t.Fatal("the child did not start")
	}
	child, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = windows.TerminateProcess(child, 1)
		_ = windows.CloseHandle(child)
	})
	return child
}

// wantEnded fails the test unless child ends within a few seconds.
func wantEnded(t *testing.T, child windows.Handle) {
	t.Helper()
	if s, err := windows.WaitForSingleObject(child, 5000); err != nil || s != windows.WAIT_OBJECT_0 {
		t.Errorf("the child is still running (%v, %v)", s, err)
	}
}

// Cancelling a network command ends what it started: here a PowerShell that
// starts another program, as git starts ssh.
func TestCancelEndsTheWholeJob(t *testing.T) {
	t.Parallel()

	pidFile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", startsPing(pidFile)+"; Start-Sleep 60")
	cmd.WaitDelay = netWaitDelay
	done := make(chan error, 1)
	go func() { done <- runNet(cmd, false, "") }()

	child := openPing(t, pidFile)
	cancel()
	select {
	case err := <-done:
		if err == nil || errors.Is(err, exec.ErrWaitDelay) {
			t.Errorf("err = %v, want a failed command", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not stop")
	}
	wantEnded(t, child)
}

// What a command that ended by itself left running, such as git's background
// gc, goes on.
func TestAFinishedCommandLeavesItsChildrenAlone(t *testing.T) {
	t.Parallel()

	pidFile := filepath.Join(t.TempDir(), "pid")
	cmd := exec.CommandContext(context.Background(), "powershell", "-NoProfile", "-Command", startsPing(pidFile))
	if err := runNet(cmd, false, ""); err != nil {
		t.Fatal(err)
	}
	child := openPing(t, pidFile)
	if s, err := windows.WaitForSingleObject(child, 500); err != nil || s != uint32(windows.WAIT_TIMEOUT) {
		t.Errorf("the child ended with the command (%v, %v)", s, err)
	}
}

// helperNetEnv makes TestHelperRunNet run a network command that starts a
// ping, writing the ping's process id to the file it names.
const helperNetEnv = "TASKER_HELPER_RUN_NET"

func TestHelperRunNet(t *testing.T) {
	pidFile := os.Getenv(helperNetEnv)
	if pidFile == "" {
		return
	}
	cmd := exec.CommandContext(context.Background(), "powershell", "-NoProfile", "-Command", startsPing(pidFile)+"; Start-Sleep 60")
	fmt.Println(runNet(cmd, false, ""))
}

// Killing tasker itself, as the Task Manager does, ends what its network
// command started too.
func TestKillingTaskerEndsTheWholeJob(t *testing.T) {
	t.Parallel()

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	helper := exec.Command(self, "-test.run=^TestHelperRunNet$")
	// Killed, the helper cannot remove its temporary home; the test's end does.
	helper.Env = append(os.Environ(), helperNetEnv+"="+pidFile, "TMP="+dir, "TEMP="+dir)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = helper.Process.Kill()
		_ = helper.Wait()
	}()

	child := openPing(t, pidFile)
	if err := helper.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	wantEnded(t, child)
}
