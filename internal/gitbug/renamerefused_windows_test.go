//go:build windows

package gitbug_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/testrepo"
)

// boardRefFile is the loose file of the board ref in the repository at dir.
func boardRefFile(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, ".git", "refs", "tasker", "data")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the board ref is not a loose file: %v", err)
	}
	return path
}

// Windows refuses to rename over a file another process has open. A reader
// holding the board ref for a moment delays the write; it must not fail it.
func TestWriteWaitsForAReaderOfTheRef(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := create(t, dir, "A")
	r := openRepo(t, dir)
	defer closeRepo(t, r)

	f, err := os.Open(boardRefFile(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(100 * time.Millisecond)
		f.Close()
		close(released)
	}()
	defer func() { <-released }()

	if err := r.SetLabels(id, []string{"x"}, nil); err != nil {
		t.Fatalf("SetLabels while the ref was read: %v", err)
	}
	if got := labelsOf(t, r, id); !contains(got, "x") {
		t.Errorf("labels %v lack x", got)
	}
}

// A rename refused for good (a read-only ref) is given up on within the
// retry window, with the rename's own error.
func TestWriteGivesUpOnARefThatStaysLocked(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := create(t, dir, "A")
	r := openRepo(t, dir)
	defer closeRepo(t, r)

	ref := boardRefFile(t, dir)
	if err := os.Chmod(ref, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ref, 0o644) })

	start := time.Now()
	err := r.SetLabels(id, []string{"x"}, nil)
	if err == nil {
		t.Fatal("SetLabels on a read-only ref succeeded")
	}
	if _, ok := errors.AsType[*os.LinkError](err); !ok {
		t.Errorf("error %v (%T) is not the rename's", err, err)
	}
	if strings.Contains(err.Error(), "kept changing") {
		t.Errorf("error %q blames other writers", err)
	}
	// The window is a second; the rest is slack for a loaded machine.
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("gave up after %v, want under 30s", d)
	}
}
