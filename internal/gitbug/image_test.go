package gitbug

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// storeImage stores data as an image and returns its hash.
func storeImage(t *testing.T, r *Repo, data string) string {
	t.Helper()
	hash, err := r.StoreImage([]byte(data))
	ok(t, err)
	return hash
}

// imagesHeld is r.ImageRefs as a sorted list.
func imagesHeld(t *testing.T, r *Repo) []string {
	t.Helper()
	refs, err := r.ImageRefs()
	ok(t, err)
	var held []string
	for h := range refs {
		held = append(held, h)
	}
	slices.Sort(held)
	return held
}

func TestStoreImage(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	id := create(t, r, "A")
	before := runGit(t, dir, "log", "--all", "--format=%H")

	data := "\x89PNG\r\n\x1a\n\x00\xff picture \n"
	hash := storeImage(t, r, data)
	if again := storeImage(t, r, data); again != hash {
		t.Errorf("stored again as %s, want %s", again, hash)
	}
	ref := "refs/tasker/images/" + hash
	if got := refOf(t, dir, ref); got != hash {
		t.Errorf("%s = %q, want the blob", ref, got)
	}
	if got := strings.TrimSpace(runGit(t, dir, "cat-file", "-t", ref)); got != "blob" {
		t.Errorf("%s points at a %s, want a blob", ref, got)
	}
	if after := runGit(t, dir, "log", "--all", "--format=%H"); after != before {
		t.Errorf("git log --all changed from\n%s to\n%s", before, after)
	}
	got, err := r.ReadImageData(hash)
	ok(t, err)
	if !bytes.Equal(got, []byte(data)) {
		t.Errorf("read back %q, want %q", got, data)
	}
	if held := imagesHeld(t, r); !slices.Equal(held, []string{hash}) {
		t.Errorf("held = %v, want %s", held, hash)
	}

	snaps, unreadable, err := openJournal(t, dir).Snapshots()
	ok(t, err)
	if len(snaps) != 1 || snaps[0].ID != id || len(unreadable) != 0 {
		t.Errorf("board = %v, %v; want the one task", snaps, unreadable)
	}
}

// An image that a git gc packed after the board was opened still reads.
func TestReadImageDataPackedMeanwhile(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeImage(t, r, "picture")
	runGit(t, dir, "gc", "--quiet", "--prune=now")
	got, err := r.ReadImageData(hash)
	if err != nil || string(got) != "picture" {
		t.Errorf("read %q, %v", got, err)
	}
}

func TestHoldAndDropImages(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	a, b, c := storeImage(t, r, "a"), storeImage(t, r, "b"), storeImage(t, r, "c")
	absent := strings.Repeat("ab", 20)
	ok(t, r.DropImages(nil))
	ok(t, r.DropImages([]string{a, b, a, absent}))
	if held := imagesHeld(t, r); !slices.Equal(held, []string{c}) {
		t.Errorf("held = %v, want %s alone", held, c)
	}
	ok(t, r.HoldImage(a))
	ok(t, r.HoldImage(a))
	if refOf(t, dir, "refs/tasker/images/"+a) != a {
		t.Error("the image is not held again")
	}
	if err := r.HoldImage(absent); err == nil {
		t.Error("holding a blob that is not here did not fail")
	}
}

// Hashes come from other people's boards: nothing but a full lower-case hash
// may reach git.
func TestImageHashesAreChecked(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeImage(t, r, "a")
	create(t, r, "A")
	commit := refOf(t, dir, boardRefName)
	for _, bad := range []string{"", "HEAD", "--all", hash[:7], strings.ToUpper(hash), hash + "\n",
		hash + "\ndelete " + boardRefName, "../data", boardRefName, commit} {
		if err := r.HoldImage(bad); err == nil {
			t.Errorf("HoldImage(%q) did not fail", bad)
		}
		if _, err := r.ReadImageData(bad); err == nil {
			t.Errorf("ReadImageData(%q) did not fail", bad)
		}
		ok(t, r.DropImages([]string{bad}))
	}
	if held := imagesHeld(t, r); !slices.Equal(held, []string{hash}) {
		t.Errorf("held = %v, want %s", held, hash)
	}
	if refOf(t, dir, boardRefName) != commit {
		t.Error("the board moved")
	}
}

func TestImageRefsSkipsStrangers(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	create(t, r, "A")
	commit := refOf(t, dir, boardRefName)
	mine, other := storeImage(t, r, "mine"), storeImage(t, r, "other")
	ok(t, r.DropImages([]string{other}))
	wrong := strings.Repeat("ab", 20)
	strangers := map[string]string{"probe": other, wrong: other, commit: commit}
	var names []string
	for name, target := range strangers {
		runGit(t, dir, "update-ref", "refs/tasker/images/"+name, target)
		names = append(names, name)
	}

	if held := imagesHeld(t, r); !slices.Equal(held, []string{mine}) {
		t.Errorf("held = %v, want %s", held, mine)
	}
	ok(t, r.DropImages(names))
	for name, target := range strangers {
		if got := refOf(t, dir, "refs/tasker/images/"+name); got != target {
			t.Errorf("%s = %q, want it left at %s", name, got, target)
		}
	}

	// Nor is a stranger in an image's place overwritten.
	runGit(t, dir, "update-ref", "refs/tasker/images/"+other, mine)
	if err := r.HoldImage(other); err == nil {
		t.Error("HoldImage took over a stranger's ref")
	}
	if got := refOf(t, dir, "refs/tasker/images/"+other); got != mine {
		t.Errorf("the stranger's ref = %q, want it left at %s", got, mine)
	}
}

// Dropping an image ref that is a symbolic one leaves the ref it names.
func TestDropImagesKeepsASymrefsTarget(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeImage(t, r, "a")
	runGit(t, dir, "update-ref", "refs/tags/keep", hash)
	runGit(t, dir, "symbolic-ref", "refs/tasker/images/"+hash, "refs/tags/keep")
	ok(t, r.DropImages([]string{hash}))
	if refOf(t, dir, "refs/tags/keep") != hash {
		t.Error("the tag is gone")
	}
	if held := imagesHeld(t, r); len(held) != 0 {
		t.Errorf("held = %v, want none", held)
	}
}

func TestLabelsEver(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	id := create(t, r, "A", "t:alias:a1", "t:img:1:x")
	ok(t, r.SetLabels(id, []string{"t:img:2:x", "plain"}, []string{"t:img:1:x"}))
	ok(t, r.SetLabels(id, nil, []string{"t:img:2:x"}))
	ok(t, r.SetLabels(id, []string{"t:img:1:x"}, nil))
	got, err := r.LabelsEver(id, task.ImagePrefix)
	ok(t, err)
	if want := []string{"t:img:1:x", "t:img:2:x"}; !slices.Equal(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
	if _, err := r.LabelsEver(strings.Repeat("ab", 32), task.ImagePrefix); err == nil {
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
