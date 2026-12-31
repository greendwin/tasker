package gitbug

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// storeFile stores data as a file and returns its hash.
func storeFile(t *testing.T, r *Repo, data string) string {
	t.Helper()
	hash, err := r.StoreFile([]byte(data))
	ok(t, err)
	return hash
}

// filesHeld is r.FileRefs as a sorted list.
func filesHeld(t *testing.T, r *Repo) []string {
	t.Helper()
	refs, err := r.FileRefs()
	ok(t, err)
	var held []string
	for h := range refs {
		held = append(held, h)
	}
	slices.Sort(held)
	return held
}

func TestStoreFile(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	id := create(t, r, "A")
	before := runGit(t, dir, "log", "--all", "--format=%H")

	data := "\x89PNG\r\n\x1a\n\x00\xff picture \n"
	hash := storeFile(t, r, data)
	if again := storeFile(t, r, data); again != hash {
		t.Errorf("stored again as %s, want %s", again, hash)
	}
	ref := "refs/tasker/files/" + hash
	if got := refOf(t, dir, ref); got != hash {
		t.Errorf("%s = %q, want the blob", ref, got)
	}
	if got := strings.TrimSpace(runGit(t, dir, "cat-file", "-t", ref)); got != "blob" {
		t.Errorf("%s points at a %s, want a blob", ref, got)
	}
	if after := runGit(t, dir, "log", "--all", "--format=%H"); after != before {
		t.Errorf("git log --all changed from\n%s to\n%s", before, after)
	}
	got, err := r.ReadFileData(hash, 1<<20)
	ok(t, err)
	if !bytes.Equal(got, []byte(data)) {
		t.Errorf("read back %q, want %q", got, data)
	}
	if held := filesHeld(t, r); !slices.Equal(held, []string{hash}) {
		t.Errorf("held = %v, want %s", held, hash)
	}

	snaps, unreadable, err := openJournal(t, dir).Snapshots()
	ok(t, err)
	if len(snaps) != 1 || snaps[0].ID != id || len(unreadable) != 0 {
		t.Errorf("board = %v, %v; want the one task", snaps, unreadable)
	}
}

// A file that a git gc packed after the board was opened still reads.
func TestReadFileDataPackedMeanwhile(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeFile(t, r, "picture")
	runGit(t, dir, "gc", "--quiet", "--prune=now")
	got, err := r.ReadFileData(hash, 1<<20)
	if err != nil || string(got) != "picture" {
		t.Errorf("read %q, %v", got, err)
	}
}

// drop deletes the refs of hashes by the board as it is.
func drop(t *testing.T, r *Repo, hashes []string) {
	t.Helper()
	board, err := r.BoardTip()
	ok(t, err)
	ok(t, r.DropFiles(hashes, board))
}

func TestHoldAndDropFiles(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	create(t, r, "A")
	a, b, c := storeFile(t, r, "a"), storeFile(t, r, "b"), storeFile(t, r, "c")
	absent := strings.Repeat("ab", 20)
	drop(t, r, nil)
	drop(t, r, []string{a, b, a, absent})
	if held := filesHeld(t, r); !slices.Equal(held, []string{c}) {
		t.Errorf("held = %v, want %s alone", held, c)
	}
	ok(t, r.HoldFile(a))
	ok(t, r.HoldFile(a))
	if refOf(t, dir, "refs/tasker/files/"+a) != a {
		t.Error("the file is not held again")
	}
	if err := r.HoldFile(absent); err == nil {
		t.Error("holding a blob that is not here did not fail")
	}
}

// Hashes come from other people's boards: nothing but a full lower-case hash
// may reach git.
func TestFileHashesAreChecked(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeFile(t, r, "a")
	create(t, r, "A")
	commit := refOf(t, dir, boardRefName)
	for _, bad := range []string{"", "HEAD", "--all", hash[:7], strings.ToUpper(hash), hash + "\n",
		hash + "\ndelete " + boardRefName, "../data", boardRefName, commit} {
		if err := r.HoldFile(bad); err == nil {
			t.Errorf("HoldFile(%q) did not fail", bad)
		}
		if _, err := r.ReadFileData(bad, 1<<20); err == nil {
			t.Errorf("ReadFileData(%q) did not fail", bad)
		}
		drop(t, r, []string{bad})
	}
	if held := filesHeld(t, r); !slices.Equal(held, []string{hash}) {
		t.Errorf("held = %v, want %s", held, hash)
	}
	if refOf(t, dir, boardRefName) != commit {
		t.Error("the board moved")
	}
}

func TestFileRefsSkipsStrangers(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	create(t, r, "A")
	commit := refOf(t, dir, boardRefName)
	mine, other := storeFile(t, r, "mine"), storeFile(t, r, "other")
	drop(t, r, []string{other})
	wrong := strings.Repeat("ab", 20)
	strangers := map[string]string{"probe": other, wrong: other, commit: commit}
	var names []string
	for name, target := range strangers {
		runGit(t, dir, "update-ref", "refs/tasker/files/"+name, target)
		names = append(names, name)
	}

	if held := filesHeld(t, r); !slices.Equal(held, []string{mine}) {
		t.Errorf("held = %v, want %s", held, mine)
	}
	drop(t, r, names)
	for name, target := range strangers {
		if got := refOf(t, dir, "refs/tasker/files/"+name); got != target {
			t.Errorf("%s = %q, want it left at %s", name, got, target)
		}
	}

	// Nor is a stranger in a file's place overwritten.
	runGit(t, dir, "update-ref", "refs/tasker/files/"+other, mine)
	if err := r.HoldFile(other); err == nil {
		t.Error("HoldFile took over a stranger's ref")
	}
	if got := refOf(t, dir, "refs/tasker/files/"+other); got != mine {
		t.Errorf("the stranger's ref = %q, want it left at %s", got, mine)
	}
}

// Dropping a file ref that is a symbolic one leaves the ref it names.
func TestDropFilesKeepsASymrefsTarget(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	create(t, r, "A")
	hash := storeFile(t, r, "a")
	runGit(t, dir, "update-ref", "refs/tags/keep", hash)
	runGit(t, dir, "symbolic-ref", "refs/tasker/files/"+hash, "refs/tags/keep")
	drop(t, r, []string{hash})
	if refOf(t, dir, "refs/tags/keep") != hash {
		t.Error("the tag is gone")
	}
	if held := filesHeld(t, r); len(held) != 0 {
		t.Errorf("held = %v, want none", held)
	}
}

func TestLabelsEver(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	id := create(t, r, "A", "t:alias:a1", "t:file:1:x")
	ok(t, r.SetLabels(id, []string{"t:file:2:x", "plain"}, []string{"t:file:1:x"}))
	ok(t, r.SetLabels(id, nil, []string{"t:file:2:x"}))
	ok(t, r.SetLabels(id, []string{"t:file:1:x"}, nil))
	got, err := r.LabelsEver(id, task.FilePrefix)
	ok(t, err)
	if want := []string{"t:file:1:x", "t:file:2:x"}; !slices.Equal(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
	if _, err := r.LabelsEver(strings.Repeat("ab", 32), task.FilePrefix); err == nil {
		t.Error("a task that is not there gave no error")
	}
}

func TestHasRemote(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	if has, err := r.HasRemote(); err != nil || has {
		t.Errorf("HasRemote = %v, %v; want false", has, err)
	}
	runGit(t, dir, "remote", "add", "up", t.TempDir())
	if has, err := r.HasRemote(); err != nil || !has {
		t.Errorf("HasRemote = %v, %v; want true", has, err)
	}
}

// One file whose data is lost does not hide the others from what lists them,
// such as cleanup.
func TestFileRefsPastALostFile(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	good := storeFile(t, r, "good")
	runGit(t, dir, "pack-refs", "--all")
	lost := strings.Repeat("b", 40)
	ok(t, os.MkdirAll(filepath.Join(dir, ".git", "refs", "tasker", "files"), 0o755))
	ok(t, os.WriteFile(filepath.Join(dir, ".git", "refs", "tasker", "files", lost), []byte(lost+"\n"), 0o644))
	refs, err := r.FileRefs()
	if err != nil || !maps.Equal(refs, map[string]int64{good: int64(len("good"))}) {
		t.Errorf("refs = %v, %v; want the good file alone", refs, err)
	}
}
