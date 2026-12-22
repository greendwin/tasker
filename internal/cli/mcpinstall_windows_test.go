//go:build windows

package cli

import (
	"syscall"
	"testing"
)

// An 8.3 short name of this binary is this binary.
func TestMcpInstallPathCheckShortName(t *testing.T) {
	self := tempFile(t, "tasker-long-name.exe")
	long, err := syscall.UTF16PtrFromString(self)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, syscall.MAX_PATH)
	n, err := syscall.GetShortPathName(long, &buf[0], uint32(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	short := syscall.UTF16ToString(buf[:n])
	t.Logf("short name: %s", short)
	if short == self {
		t.Skip("8.3 short names are off on this volume")
	}
	stubTasker(t, short, nil, self)
	out, errOut, code := runInstall(t, t.TempDir())
	if code != 0 || out != installScreen || errOut != "" {
		t.Errorf("short name %s: exit %d, stderr %q", short, code, errOut)
	}
}
