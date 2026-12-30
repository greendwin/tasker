package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// An overwrite that fails leaves what was there and no file of its own.
func TestWriteImageFailureLeavesNothing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	kept := filepath.Join(dir, "a.png", "kept") // a folder with a file cannot be replaced
	if err := os.Mkdir(filepath.Dir(kept), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kept, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeImage(filepath.Dir(kept), []byte("new"), true); err == nil {
		t.Error("a folder was overwritten")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("the folder holds %v, %v; want a.png alone", entries, err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Error(err)
	}
}
