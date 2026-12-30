package gitbug

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

func TestDiskUse(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	create(t, r, "A")
	hash := storeFile(t, r, string(bytes.Repeat([]byte{0}, 1<<20)))

	check := func(when string) {
		t.Helper()
		use, err := r.DiskUse()
		ok(t, err)
		size, found := use.Files[hash]
		if !found || size <= 0 || size > 100<<10 {
			t.Errorf("%s: 1 MB of zeros takes %d (found %v), want far below 100 KB", when, size, found)
		}
		if use.History <= 0 {
			t.Errorf("%s: history = %d, want more than 0", when, use.History)
		}
		if len(use.Files) != 1 {
			t.Errorf("%s: files = %v, want only the one held", when, use.Files)
		}
	}
	check("loose")
	runGit(t, dir, "gc", "-q")
	check("after gc")
}

func TestDiskUseNoBoardAndLostObject(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	use, err := r.DiskUse()
	ok(t, err)
	if use.History != 0 || len(use.Files) != 0 {
		t.Errorf("no board: %+v, want nothing", use)
	}

	// A ref whose object was lost is not here.
	hash := storeFile(t, r, "lost soon")
	kept := storeFile(t, r, "kept")
	obj := runGit(t, dir, "rev-parse", "--git-path", "objects/"+hash[:2]+"/"+hash[2:])
	runGit(t, dir, "-c", "gc.auto=0", "prune-packed")
	if err := removeObject(dir, obj); err != nil {
		t.Fatal(err)
	}
	use, err = r.DiskUse()
	ok(t, err)
	if _, found := use.Files[hash]; found {
		t.Errorf("a lost object is reported: %v", use.Files)
	}
	if _, found := use.Files[kept]; !found {
		t.Errorf("the other file is missing: %v", use.Files)
	}
	if !slices.Equal(use.Lost, []string{hash}) {
		t.Errorf("lost = %q, want %s", use.Lost, hash)
	}
}

// removeObject deletes a loose object file; rel is as git gave it.
func removeObject(dir, rel string) error {
	if !filepath.IsAbs(rel) {
		rel = filepath.Join(dir, rel)
	}
	return os.Remove(rel)
}

func TestDiskUseIgnoresRefNotNamedForItsBlob(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	real := storeFile(t, r, "real")
	other := runGitIn(t, dir, "other", "hash-object", "-w", "--stdin")
	fake := runGitIn(t, dir, "an object that exists, held by no ref", "hash-object", "-w", "--stdin")
	runGit(t, dir, "update-ref", "refs/tasker/files/"+fake, other)
	use, err := r.DiskUse()
	ok(t, err)
	if _, found := use.Files[fake]; found || len(use.Files) != 1 || use.Files[real] <= 0 {
		t.Errorf("files = %v, want only %s", use.Files, real)
	}
	tree := runGit(t, dir, "write-tree")
	runGit(t, dir, "update-ref", "refs/tasker/files/"+tree, tree)
	use, err = r.DiskUse()
	ok(t, err)
	if len(use.Files) != 1 || len(use.Lost) != 0 {
		t.Errorf("with a ref at a tree: %+v, want the file alone", use)
	}
}
