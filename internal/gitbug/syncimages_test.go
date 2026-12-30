package gitbug

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
