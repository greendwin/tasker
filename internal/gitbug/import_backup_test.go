package gitbug

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestBackupNeverReplacesAFile(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	taken := filepath.Join(folder, "backup-20261209-120000.bundle")
	if err := os.WriteFile(taken, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"backup-20261209-120000-2.bundle", "backup-20261209-120000-3.bundle"} {
		got, err := reserveBackup(folder, "20261209-120000")
		if err != nil {
			t.Fatal(err)
		}
		if got != filepath.Join(folder, want) {
			t.Errorf("reserved %s, want %s", got, want)
		}
	}
	if b, _ := os.ReadFile(taken); string(b) != "keep" {
		t.Errorf("the existing backup holds %q", b)
	}
}

// The bundle is written under a temporary name and renamed when complete, so
// a backup-*.bundle is always a whole backup; a failed one leaves nothing.
func TestBackupLeavesOnlyWholeBundles(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	gitDir := filepath.Join(dir, ".git")
	folder := filepath.Join(gitDir, "tasker")

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + strings.Repeat("c", 64)}); err == nil {
		t.Fatal("a backup of a missing ref succeeded")
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("a failed backup left %v", entries)
	}

	// A step failing after git has written the bundle, before the rename.
	bundled := errors.New("test: stop after the bundle")
	prev := bundleHook
	t.Cleanup(func() { bundleHook = prev })
	bundleHook = func(tmpPath string) error {
		if _, err := os.Stat(tmpPath); err != nil {
			t.Errorf("the hook ran with no bundle at %s: %v", tmpPath, err)
		}
		return bundled
	}
	_, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id})
	bundleHook = prev
	if !errors.Is(err, bundled) {
		t.Fatalf("backup: %v, want the hook's error", err)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("a backup stopped before the rename left %v", entries)
	}

	path, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || filepath.Join(folder, entries[0].Name()) != path {
		t.Errorf("the backup folder holds %v, want %s alone", entries, path)
	}
	runGit(t, dir, "bundle", "verify", "--quiet", path)
}

// A backup-*.tmp an interrupted backup left more than staleBackupAge ago is
// removed by the next one; the bundles stay.
func TestBackupRemovesStaleTemporaries(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	gitDir := filepath.Join(dir, ".git")
	folder := filepath.Join(gitDir, "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(folder, "backup-20260101-000000-123.tmp")
	staleLock := filepath.Join(folder, "backup-20260101-000000-123.tmp.lock")
	kept := filepath.Join(folder, "backup-20260101-000000.bundle")
	for _, f := range []string{stale, staleLock, kept} {
		writeAged(t, f, staleBackupAge+time.Hour)
	}

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{stale, staleLock} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", f, err)
		}
	}
	if b, err := os.ReadFile(kept); err != nil || string(b) != "old" {
		t.Errorf("%s holds %q, %v; want it untouched", kept, b, err)
	}
}

// The stale backup-*.tmp files are found by name, not by a glob over the
// whole path: a repository whose path holds an unclosed [ (a bad pattern)
// still backs up and still loses its stale temporaries.
func TestBackupRemovesStaleTemporariesUnderAPatternPath(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	moved := filepath.Join(t.TempDir(), "proj[old")
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	gitDir := filepath.Join(moved, ".git")
	folder := filepath.Join(gitDir, "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(folder, "backup-x.tmp")
	writeAged(t, stale, staleBackupAge+time.Hour)

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id}); err != nil {
		t.Fatalf("backup under %s: %v", moved, err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("%s is still there: %v", stale, err)
	}
}

// Another run's backup-*.tmp and its lock, younger than staleBackupAge, may
// be a backup in progress: they stay. Older ones go.
func TestBackupKeepsAnotherRunsFreshTemporaries(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	gitDir := filepath.Join(dir, ".git")
	folder := filepath.Join(gitDir, "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	fresh := []string{filepath.Join(folder, "backup-x.tmp"), filepath.Join(folder, "backup-x.tmp.lock")}
	stale := []string{filepath.Join(folder, "backup-y.tmp"), filepath.Join(folder, "backup-y.tmp.lock")}
	for _, f := range fresh {
		writeAged(t, f, 0)
	}
	for _, f := range stale {
		writeAged(t, f, 25*time.Hour)
	}

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id}); err != nil {
		t.Fatal(err)
	}
	for _, f := range fresh {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s is gone: %v", f, err)
		}
	}
	for _, f := range stale {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", f, err)
		}
	}
}

// A failed backup removes its own temporary bundle and the lock git bundle
// left beside it, and leaves another run's alone.
func TestBackupRemovesItsOwnTemporaryOnFailure(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	gitDir := filepath.Join(dir, ".git")
	folder := filepath.Join(gitDir, "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(folder, "backup-other.tmp")
	writeAged(t, other, 0)
	stop := errors.New("test: stop after the bundle")
	prev := bundleHook
	t.Cleanup(func() { bundleHook = prev })
	bundleHook = func(tmpPath string) error {
		// As git bundle leaves it when interrupted.
		if err := os.WriteFile(tmpPath+".lock", nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return stop
	}

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id}); !errors.Is(err, stop) {
		t.Fatalf("backup: %v, want the hook's error", err)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(other) {
		t.Errorf("the backup folder holds %v, want %s alone", entries, other)
	}
}
