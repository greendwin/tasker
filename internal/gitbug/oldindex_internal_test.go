package gitbug

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/testrepo"
)

// writeOldIndex writes a file last modified age ago.
func writeOldIndex(t *testing.T, path string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("index"), 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRemovesTheIndexOfEarlierVersions(t *testing.T) {
	t.Parallel()

	const old, recent = 60 * 24 * time.Hour, 8 * 24 * time.Hour
	for _, test := range []struct {
		name    string
		db, wal time.Duration
		kept    bool
	}{
		{"unused for long", old, old, false},
		{"in use", recent, recent, true},
		{"in use, not written back yet", old, recent, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			createTask(t, dir, "A")
			index := func(namespace string) string { return filepath.Join(dir, ".git", namespace, oldIndexFile) }
			for _, namespace := range []string{boardNamespace, oldNamespace} {
				writeOldIndex(t, index(namespace), test.db)
				writeOldIndex(t, index(namespace)+"-wal", test.wal)
				writeOldIndex(t, index(namespace)+"-shm", test.wal)
			}

			withRepo(t, dir, func(*Repo) {})

			for _, suffix := range []string{"", "-wal", "-shm"} {
				if _, err := os.Stat(index(boardNamespace) + suffix); (err == nil) != test.kept {
					t.Errorf("index%s: %v, want kept = %v", suffix, err, test.kept)
				}
				// git-bug's own index, which a git-bug installed here uses
				if _, err := os.Stat(index(oldNamespace) + suffix); err != nil {
					t.Errorf("git-bug's index%s: %v", suffix, err)
				}
			}
		})
	}
}
