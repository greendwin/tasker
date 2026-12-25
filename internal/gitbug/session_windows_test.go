package gitbug

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Cancelling a network command ends what it started: here a PowerShell that
// starts another, as git starts ssh.
func TestCancelEndsTheWholeJob(t *testing.T) {
	t.Parallel()

	pidFile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	script := `$p = Start-Process -PassThru -WindowStyle Hidden ping -ArgumentList '-n','60','127.0.0.1'; ` +
		`Set-Content -Path '` + pidFile + `.tmp' -Value $p.Id; Move-Item '` + pidFile + `.tmp' '` + pidFile + `'; Start-Sleep 60`
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", script)
	cmd.WaitDelay = netWaitDelay
	done := make(chan error, 1)
	go func() { done <- runNet(cmd, false) }()

	pid := 0
	for end := time.Now().Add(30 * time.Second); pid == 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if pid == 0 {
		t.Fatal("the child did not start")
	}
	child, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(child) }()
	cancel()
	select {
	case err := <-done:
		if err == nil || errors.Is(err, exec.ErrWaitDelay) {
			t.Errorf("err = %v, want a failed command", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not stop")
	}
	if s, err := windows.WaitForSingleObject(child, 5000); err != nil || s != windows.WAIT_OBJECT_0 {
		t.Errorf("the child is still running (%v, %v)", s, err)
	}
}
