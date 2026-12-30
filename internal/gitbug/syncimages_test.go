package gitbug

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// allImages answers life for every image it is asked about.
func allImages(life task.ImageLife) func([]string) (map[string]task.ImageLife, error) {
	return func(hashes []string) (map[string]task.ImageLife, error) {
		lives := map[string]task.ImageLife{}
		for _, h := range hashes {
			lives[h] = life
		}
		return lives, nil
	}
}

func syncImagesOK(t *testing.T, dir string, lives func([]string) (map[string]task.ImageLife, error)) SyncResult {
	t.Helper()
	res, err := Sync(dir, SyncOptions{Stderr: io.Discard, ImageLives: lives})
	ok(t, err)
	return res
}

// putImages stores n images in dir, each under its ref.
func putImages(t *testing.T, dir string, n int) []string {
	t.Helper()
	files := t.TempDir()
	args := []string{"hash-object", "-w", "--no-filters", "--"}
	for i := range n {
		f := filepath.Join(files, fmt.Sprint(i))
		ok(t, os.WriteFile(f, []byte(fmt.Sprintf("picture %d", i)), 0o644))
		args = append(args, f)
	}
	hashes := strings.Fields(runGit(t, dir, args...))
	var cmds strings.Builder
	for _, h := range hashes {
		fmt.Fprintf(&cmds, "create %s %s\n", imageRefPrefix+h, h)
	}
	runGitIn(t, dir, cmds.String(), "update-ref", "--stdin")
	return hashes
}

func countRefs(t *testing.T, dir string) int {
	t.Helper()
	return len(strings.Fields(runGit(t, dir, "for-each-ref", "--format=%(refname)", imageRefPrefix)))
}

// More images than one git command takes.
func TestSyncManyImages(t *testing.T) {
	t.Parallel()

	const n = maxImageRefspecs + 1
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	putImages(t, a, n)
	if res := syncImagesOK(t, a, allImages(task.ImageLive)); res.ImagesSent != n || countRefs(t, remote) != n {
		t.Errorf("sent %d, the remote has %d, want %d", res.ImagesSent, countRefs(t, remote), n)
	}
	if res := syncImagesOK(t, b, allImages(task.ImageLive)); res.ImagesReceived != n || countRefs(t, b) != n {
		t.Errorf("received %d, B has %d, want %d", res.ImagesReceived, countRefs(t, b), n)
	}
	res := syncImagesOK(t, b, allImages(task.ImageDead))
	if countRefs(t, remote) != 0 || countRefs(t, b) != 0 || len(res.Warnings) != 0 {
		t.Errorf("the remote has %d, B %d, want none; warnings %q", countRefs(t, remote), countRefs(t, b), res.Warnings)
	}
}

// Only what is still dead right before the deletion goes.
func TestSyncAsksAgainBeforeDeleting(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	putImages(t, a, 1)
	syncImagesOK(t, a, allImages(task.ImageLive))
	for _, then := range []task.ImageLife{task.ImageLive, task.ImageUnknown} {
		asked := 0
		syncImagesOK(t, a, func(hashes []string) (map[string]task.ImageLife, error) {
			if asked++; asked == 1 {
				return allImages(task.ImageDead)(hashes)
			}
			return allImages(then)(hashes)
		})
		if asked < 2 || countRefs(t, remote) != 1 || countRefs(t, a) != 1 {
			t.Errorf("asked %d times; the remote has %d and A %d, want both to keep the image", asked, countRefs(t, remote), countRefs(t, a))
		}
	}
}

// A ref on the remote that came to point at something else is not deleted.
func TestSyncDeletesOnlyTheImageItListed(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	ref := imageRefPrefix + putImages(t, a, 1)[0]
	syncImagesOK(t, a, allImages(task.ImageLive))
	other := runGitIn(t, remote, "something else", "hash-object", "-w", "--stdin")
	asked := 0
	res := syncImagesOK(t, a, func(hashes []string) (map[string]task.ImageLife, error) {
		if asked++; asked == 2 { // right before the deletion
			runGit(t, remote, "update-ref", ref, other)
		}
		return allImages(task.ImageDead)(hashes)
	})
	if got := refOf(t, remote, ref); got != other {
		t.Errorf("the remote's ref is at %q, want %q", got, other)
	}
	if want := "images: origin refused to delete 1 image: [rejected] (stale info)"; !slices.Equal(res.Warnings, []string{want}) {
		t.Errorf("warnings = %q, want %q", res.Warnings, want)
	}
}

// The remote's board gained commits this sync has not seen: one may use the
// image again. Serial: it sets afterSyncPush.
func TestSyncDeletesNothingWhenTheRemoteMovedOn(t *testing.T) {
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	putImages(t, a, 1)
	syncImagesOK(t, a, allImages(task.ImageLive))
	syncOK(t, b)
	writeTask(t, a, "A2")
	onSyncPush(t, func() {
		syncOK(t, b)
		writeTask(t, b, "B")
		syncOK(t, b)
	})
	res := syncImagesOK(t, a, allImages(task.ImageDead))
	if countRefs(t, remote) != 1 || countRefs(t, a) != 1 || len(res.Warnings) != 0 {
		t.Errorf("the remote has %d and A %d, want both to keep the image; warnings %q", countRefs(t, remote), countRefs(t, a), res.Warnings)
	}
	syncImagesOK(t, a, allImages(task.ImageDead))
	if countRefs(t, remote) != 0 || countRefs(t, a) != 0 {
		t.Error("the next sync left the image")
	}
}

// Another clone deletes an image, dead on the board it has, while this one sends
// the board that names it again. Serial: it swaps a seam.
func TestSyncSendsAgainWhatWasDeletedMeanwhile(t *testing.T) {
	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	hashes := putImages(t, a, 2)
	syncImagesOK(t, a, allImages(task.ImageLive))
	writeTask(t, a, "A2")
	onSyncPush(t, func() { runGit(t, remote, "update-ref", "-d", imageRefPrefix+hashes[0]) })
	res := syncImagesOK(t, a, allImages(task.ImageLive))
	if countRefs(t, remote) != 2 || res.ImagesSent != 1 || len(res.Warnings) != 0 {
		t.Errorf("the remote has %d images and %d were sent, want 2 and 1; warnings %q", countRefs(t, remote), res.ImagesSent, res.Warnings)
	}
}

func TestSyncOffersARefusedImageOnce(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	putImages(t, a, 1)
	hook := "#!/bin/sh\ncase $1 in refs/tasker/images/*) echo $1 >> offered; exit 1;; esac\n"
	ok(t, os.MkdirAll(filepath.Join(remote, "hooks"), 0o755))
	ok(t, os.WriteFile(filepath.Join(remote, "hooks", "update"), []byte(hook), 0o755))
	res := syncImagesOK(t, a, allImages(task.ImageLive))
	offered, err := os.ReadFile(filepath.Join(remote, "offered"))
	ok(t, err)
	if n := strings.Count(string(offered), "\n"); n != 1 || res.ImagesSent != 0 || len(res.Warnings) != 1 {
		t.Errorf("offered %d times and %d sent, want once and none; warnings %q", n, res.ImagesSent, res.Warnings)
	}
}

// Between the last look at the remote and the deletion come other image steps,
// which may take long. A board that arrives there meanwhile may use the image
// again, and this clone's board cannot tell.
func TestSyncDeletesNothingWhenTheRemoteMovesMeanwhile(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		during int // which question the remote's board moves in
		only   bool
	}{
		{"at the first question", 1, false},
		{"right before the deletion", 2, false},
		{"with the image here alone", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			remote := newRemote(t)
			a, b := newClone(t, remote), newClone(t, remote)
			writeTask(t, a, "A")
			hash := putImages(t, a, 1)[0]
			syncImagesOK(t, a, allImages(task.ImageLive))
			syncOK(t, b)
			onRemote := 1
			if tc.only {
				runGit(t, remote, "update-ref", "-d", imageRefPrefix+hash)
				onRemote = 0
			}
			asked, moved := 0, ""
			res := syncImagesOK(t, a, func(hashes []string) (map[string]task.ImageLife, error) {
				if asked++; asked == tc.during {
					writeTask(t, b, "B")
					syncOK(t, b)
					moved = refOf(t, remote, boardRefName)
				}
				return allImages(task.ImageDead)(hashes)
			})
			if countRefs(t, remote) != onRemote || countRefs(t, a) != 1 || len(res.Warnings) != 0 {
				t.Errorf("the remote has %d and A %d, want %d and 1; warnings %q", countRefs(t, remote), countRefs(t, a), onRemote, res.Warnings)
			}
			if got := refOf(t, remote, boardRefName); moved == "" || got != moved {
				t.Errorf("the remote's board is at %q, want B's %q", got, moved)
			}
			syncImagesOK(t, a, allImages(task.ImageDead))
			if countRefs(t, remote) != 0 || countRefs(t, a) != 0 {
				t.Error("the next sync left the image")
			}
		})
	}
}

// Without atomic pushes the deletion cannot be tied to the board.
func TestSyncDeletesNothingWithoutAtomicPush(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	runGit(t, remote, "config", "receive.advertiseAtomic", "false")
	a := newClone(t, remote)
	id := writeTask(t, a, "A")
	putImages(t, a, 1)
	res := syncImagesOK(t, a, allImages(task.ImageLive))
	wantSent(t, res, id)
	res = syncImagesOK(t, a, allImages(task.ImageDead))
	if countRefs(t, remote) != 1 || countRefs(t, a) != 1 {
		t.Errorf("the remote has %d and A %d, want both to keep the image", countRefs(t, remote), countRefs(t, a))
	}
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "images: ") {
		t.Errorf("warnings = %q, want one of images", res.Warnings)
	}
}

// objectFile is where dir has the object hash.
func objectFile(dir, hash string) string {
	return filepath.Join(dir, ".git", "objects", hash[:2], hash[2:])
}

// loseImage removes the data of an image from dir and leaves its ref.
func loseImage(t *testing.T, dir, hash string) (object string) {
	t.Helper()
	object = objectFile(dir, hash)
	ok(t, os.Chmod(object, 0o644)) // Windows does not remove a read-only file
	ok(t, os.Remove(object))
	return object
}

// git refuses to fetch while a ref's object is missing. The ref holds nothing,
// so it goes, and the image comes back from the remote.
func TestSyncReceivesPastALostImage(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	hashes := putImages(t, a, 2)
	syncImagesOK(t, a, allImages(task.ImageLive))
	syncOK(t, b)
	id := writeTask(t, b, "B")
	syncOK(t, b)
	loseImage(t, a, hashes[0])

	res := syncImagesOK(t, a, allImages(task.ImageLive))
	wantReceived(t, res, id)
	if res.ImagesReceived != 1 || countRefs(t, a) != 2 {
		t.Errorf("received %d images, A has %d, want 1 and 2", res.ImagesReceived, countRefs(t, a))
	}
	if got := runGit(t, a, "cat-file", "blob", hashes[0]); got != "picture 0" {
		t.Errorf("the image reads %q", got)
	}
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "images: ") {
		t.Errorf("warnings = %q, want one of images", res.Warnings)
	}
}

// A damaged object of an image stops git too, from receiving and from sending.
// It is of no use to anybody: the image comes back from the remote, and what is
// left of the file goes to where git's own cleanup finds it.
func TestSyncPastADamagedImage(t *testing.T) {
	t.Parallel()

	for name, content := range map[string]string{
		"empty":   "",
		"garbage": "garbage",
	} {
		for _, sends := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, sends %v", name, sends), func(t *testing.T) {
				t.Parallel()
				remote := newRemote(t)
				a, b := newClone(t, remote), newClone(t, remote)
				writeTask(t, a, "A")
				hashes := putImages(t, a, 2)
				syncImagesOK(t, a, allImages(task.ImageLive))
				syncOK(t, b)
				id := writeTask(t, b, "B")
				syncOK(t, b)
				file := loseImage(t, a, hashes[0])
				ok(t, os.WriteFile(file, []byte(content), 0o444))
				var sent []string
				if sends {
					sent = []string{writeTask(t, a, "A2")}
				}

				res := syncImagesOK(t, a, allImages(task.ImageLive))
				if !slices.Equal(res.Received, []string{id}) || !slices.Equal(res.Sent, sent) {
					t.Errorf("received %v and sent %v, want %s and %v", res.Received, res.Sent, id, sent)
				}
				if got, want := refOf(t, remote, boardRefName), refOf(t, a, boardRefName); got != want {
					t.Errorf("the remote's board is at %s, A's at %s", got, want)
				}
				if res.ImagesReceived != 1 || countRefs(t, a) != 2 {
					t.Errorf("received %d images, A has %d, want 1 and 2", res.ImagesReceived, countRefs(t, a))
				}
				if got := runGit(t, a, "cat-file", "blob", hashes[0]); got != "picture 0" {
					t.Errorf("the image reads %q", got)
				}
				if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], hashes[0]+" is damaged") {
					t.Errorf("warnings = %q, want one that names the image", res.Warnings)
				}
				aside, err := os.ReadFile(filepath.Join(filepath.Dir(file), "tmp_obj_damaged_"+hashes[0][2:]))
				if err != nil || string(aside) != content {
					t.Errorf("the damaged file is not set aside: %q, %v", aside, err)
				}
			})
		}
	}
}

// An object that is here and cannot be reached may be the only copy of an
// image: its ref stays, and the board comes all the same.
func TestSyncKeepsAnImageOutOfReach(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no folder is out of reach here")
	}

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	id := writeTask(t, b, "B")
	syncOK(t, b)

	// The image is alone in its folder: with an object of the board there the
	// board itself would be out of reach.
	used := map[string]bool{}
	for _, dir := range []string{a, remote} {
		for line := range strings.Lines(runGit(t, dir, "cat-file", "--batch-all-objects", "--batch-check=%(objectname)") + "\n") {
			used[line[:2]] = true
		}
	}
	image := ""
	for i := 0; image == "" || used[image[:2]]; i++ {
		image = runGitIn(t, a, fmt.Sprint("picture ", i), "hash-object", "--stdin")
		if !used[image[:2]] {
			runGitIn(t, a, fmt.Sprint("picture ", i), "hash-object", "-w", "--stdin")
		}
	}
	runGit(t, a, "update-ref", imageRefPrefix+image, image)
	folder := filepath.Dir(objectFile(a, image))
	ok(t, os.Chmod(folder, 0))
	reach := func() { ok(t, os.Chmod(folder, 0o755)) }
	t.Cleanup(reach)

	res := syncImagesOK(t, a, allImages(task.ImageLive))
	wantReceived(t, res, id)
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, image+" is out of reach") }) {
		t.Errorf("warnings = %q, want one that names the image", res.Warnings)
	}
	reach()
	if got := refOf(t, a, imageRefPrefix+image); got != image {
		t.Errorf("the image's ref is at %q, want %q", got, image)
	}
	if res := syncImagesOK(t, a, allImages(task.ImageLive)); res.ImagesSent != 1 || len(res.Warnings) != 0 {
		t.Errorf("sent %d images, want 1; warnings %q", res.ImagesSent, res.Warnings)
	}
}

// A file git may not open says nothing of what is in it. git goes by the name
// that is there and refuses, so this board cannot come.
func TestSyncKeepsAnImageFileItMayNotRead(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no file is unreadable here")
	}

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	image := putImages(t, a, 1)[0]
	syncImagesOK(t, a, allImages(task.ImageLive))
	syncOK(t, b)
	writeTask(t, b, "B")
	syncOK(t, b)
	file := objectFile(a, image)
	ok(t, os.Chmod(file, 0))
	if _, err := Sync(a, SyncOptions{Stderr: io.Discard, ImageLives: allImages(task.ImageLive)}); err == nil {
		t.Error("the sync went past the file: update this test and the comment above it")
	}
	ok(t, os.Chmod(file, 0o444))
	if got := runGit(t, a, "cat-file", "blob", image); got != "picture 0" || countRefs(t, a) != 1 {
		t.Errorf("the image reads %q, A has %d", got, countRefs(t, a))
	}
}

// Any other broken ref stays, and the sync fails as git does.
func TestSyncDropsNoOtherBrokenRef(t *testing.T) {
	t.Parallel()

	lost := strings.Repeat("b", 40)
	for _, tc := range []struct {
		name  string
		spoil func(t *testing.T, dir, image string) (ref string)
	}{
		{"misnamed", func(t *testing.T, dir, _ string) string { return imageRefPrefix + strings.Repeat("a", 40) }},
		{"elsewhere", func(t *testing.T, dir, _ string) string { return "refs/heads/" + lost }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			remote := newRemote(t)
			a, b := newClone(t, remote), newClone(t, remote)
			writeTask(t, a, "A")
			image := putImages(t, a, 1)[0]
			syncImagesOK(t, a, allImages(task.ImageLive))
			syncOK(t, b)
			writeTask(t, b, "B")
			syncOK(t, b)
			if ref := tc.spoil(t, a, image); ref != "" {
				file := filepath.Join(a, ".git", filepath.FromSlash(ref))
				ok(t, os.MkdirAll(filepath.Dir(file), 0o755))
				ok(t, os.WriteFile(file, []byte(lost+"\n"), 0o644))
			}
			names := func() string { return runGit(t, a, "for-each-ref", "--format=%(refname) %(objectname)") }
			before := names()
			_, err := Sync(a, SyncOptions{Stderr: io.Discard, ImageLives: allImages(task.ImageLive)})
			if err == nil || !strings.HasPrefix(err.Error(), "tasker: git fetch origin: ") {
				t.Errorf("err = %v, want git's failure to fetch", err)
			}
			if got := names(); got != before {
				t.Errorf("refs are\n%s\nwant\n%s", got, before)
			}
		})
	}
}

// Refs in the images' place that are no images: a commit under its own hash,
// and a ref not named by what it points at.
func TestSyncLeavesRefsThatAreNoImages(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	known := refOf(t, a, boardRefName)
	unknown := runGit(t, remote, "-c", "user.name=x", "-c", "user.email=x@example.com",
		"commit-tree", boardRefName+"^{tree}", "-m", "x") // A does not have it
	blob := runGitIn(t, remote, "x", "hash-object", "-w", "--stdin")
	misnamed := strings.Repeat("a", 40)
	for name, at := range map[string]string{known: known, unknown: unknown, misnamed: blob} {
		runGit(t, remote, "update-ref", imageRefPrefix+name, at)
	}
	before := refsUnder(t, remote, imageRefPrefix)

	res := syncImagesOK(t, a, allImages(task.ImageLive))
	if got := refsUnder(t, a, imageRefPrefix); got != "" || res.ImagesReceived != 0 {
		t.Errorf("A has %q and counts %d images, want none", got, res.ImagesReceived)
	}
	syncImagesOK(t, a, allImages(task.ImageDead))
	if got := refsUnder(t, remote, imageRefPrefix); got != before {
		t.Errorf("the remote has\n%s\nwant\n%s", got, before)
	}
}

// A ref here that has an image's name and is no image is not overwritten.
func TestSyncKeepsAForeignRefOfTheSameName(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	hash := putImages(t, remote, 1)[0]
	other := runGitIn(t, a, "something else", "hash-object", "-w", "--stdin")
	runGit(t, a, "update-ref", imageRefPrefix+hash, other)
	if res := syncImagesOK(t, a, allImages(task.ImageLive)); res.ImagesReceived != 0 {
		t.Errorf("received %d images", res.ImagesReceived)
	}
	if got := refOf(t, a, imageRefPrefix+hash); got != other {
		t.Errorf("the ref points at %s, want %s as before", got, other)
	}
}

// An image ref whose data is gone does not keep the board from going.
func TestSyncSendsTheBoardPastABrokenImageRef(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	id := writeTask(t, a, "A")
	lost := strings.Repeat("b", 40)
	ref := filepath.Join(a, ".git", filepath.FromSlash(imageRefPrefix+lost))
	ok(t, os.MkdirAll(filepath.Dir(ref), 0o755))
	ok(t, os.WriteFile(ref, []byte(lost+"\n"), 0o644))
	res := syncImagesOK(t, a, allImages(task.ImageLive))
	wantSent(t, res, id)
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "images: ") || !strings.Contains(res.Warnings[0], "missing object") {
		t.Errorf("warnings = %q, want one of images", res.Warnings)
	}
}

func TestSyncImageLivesFailureIsAWarning(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	id := writeTask(t, a, "A")
	putImages(t, a, 1)
	res := syncImagesOK(t, a, func([]string) (map[string]task.ImageLife, error) {
		return nil, errors.New("tasker: no\x1b[31m\nboard")
	})
	wantSent(t, res, id)
	if want := []string{"images: no[31m board"}; !slices.Equal(res.Warnings, want) {
		t.Errorf("warnings = %q, want %q", res.Warnings, want)
	}
	if countRefs(t, a) != 1 || countRefs(t, remote) != 0 {
		t.Error("images moved without an answer")
	}
}

func TestSyncInterruptedAmongImages(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	putImages(t, a, 1)
	stopWhenAsked := func() error {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_, err := Sync(a, SyncOptions{Stderr: io.Discard, Context: ctx,
			ImageLives: func(hashes []string) (map[string]task.ImageLife, error) {
				cancel()
				return allImages(task.ImageDead)(hashes)
			}})
		return err
	}
	// Before the board is sent, then after it.
	if err := stopWhenAsked(); !errors.Is(err, ErrSyncInterrupted) {
		t.Errorf("err = %v, want ErrSyncInterrupted", err)
	}
	if got := refOf(t, remote, boardRefName); got != "" {
		t.Error("the board was sent after the interrupt")
	}
	syncImagesOK(t, a, allImages(task.ImageLive))
	if err := stopWhenAsked(); !errors.Is(err, ErrSyncInterrupted) {
		t.Errorf("err = %v, want ErrSyncInterrupted", err)
	}
	if countRefs(t, a) != 1 || countRefs(t, remote) != 1 {
		t.Error("an image was deleted after the interrupt")
	}
}

// What moved before the sync failed is said, images alone included.
func TestSyncImagesSentThenBoardRefusedIsPartial(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	hook := filepath.Join(remote, "hooks", "update")
	ok(t, os.MkdirAll(filepath.Dir(hook), 0o755))
	ok(t, os.WriteFile(hook, []byte("#!/bin/sh\ncase \"$1\" in refs/tasker/data) exit 1;; esac\n"), 0o755))
	a := newClone(t, remote)
	writeTask(t, a, "A")
	putImages(t, a, 1)
	_, err := Sync(a, SyncOptions{Stderr: io.Discard, ImageLives: allImages(task.ImageLive)})
	var p *PartialSyncError
	if !errors.As(err, &p) || p.Result.ImagesSent != 1 || p.Result.Landed {
		t.Fatalf("err = %#v, want a PartialSyncError with one image", err)
	}
}
