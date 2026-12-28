//go:build windows

package gitbug

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

// A scanner holding the bundle just written delays its rename; the backup, and
// with it tasker upgrade, must not fail.
func TestBackupWaitsForAReaderOfTheBundle(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")

	released := make(chan struct{})
	prev := bundleHook
	t.Cleanup(func() { bundleHook = prev })
	bundleHook = func(tmpPath string) error {
		f, err := os.Open(tmpPath)
		if err != nil {
			return err
		}
		go func() {
			defer close(released)
			time.Sleep(100 * time.Millisecond)
			f.Close()
		}()
		return nil
	}

	path, err := backupOldRefs(filepath.Join(dir, ".git"), []string{"refs/bugs/" + id})
	<-released
	if err != nil {
		t.Fatalf("backup while the bundle was read: %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		t.Errorf("the backup %s: %v, %v; want a bundle", path, info, err)
	}
}
