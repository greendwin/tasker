package gitbug

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/entity"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// usesOf answers wanted for every file of putFiles, or cleaned, as the board's
// settled word.
func usesOf(wanted, cleaned map[string]bool) func() (task.FileUses, error) {
	return func() (task.FileUses, error) {
		return task.FileUses{Wanted: wanted, Cleaned: cleaned, Settled: true}, nil
	}
}

// pictures is the hashes of all that putFiles can store.
var pictures = func() map[string]bool {
	hashes := map[string]bool{}
	for i := range 2 * maxFileRefspecs {
		data := fmt.Sprintf("picture %d", i)
		hashes[fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(data), data))))] = true
	}
	return hashes
}()

var allWanted, allCleaned = usesOf(pictures, nil), usesOf(nil, pictures)

func syncFilesOK(t *testing.T, dir string, uses func() (task.FileUses, error)) SyncResult {
	t.Helper()
	res, err := Sync(dir, SyncOptions{Stderr: io.Discard, FileUses: uses})
	ok(t, err)
	return res
}

// putFiles stores n files in dir, each under its ref.
func putFiles(t *testing.T, dir string, n int) []string {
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
		fmt.Fprintf(&cmds, "create %s %s\n", fileRefPrefix+h, h)
	}
	runGitIn(t, dir, cmds.String(), "update-ref", "--stdin")
	return hashes
}

func countRefs(t *testing.T, dir string) int {
	t.Helper()
	return len(strings.Fields(runGit(t, dir, "for-each-ref", "--format=%(refname)", fileRefPrefix)))
}

// More files than one git command takes.
func TestSyncManyFiles(t *testing.T) {
	t.Parallel()

	const n = maxFileRefspecs + 1
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	putFiles(t, a, n)
	if res := syncFilesOK(t, a, allWanted); res.FilesSent != n || countRefs(t, remote) != n {
		t.Errorf("sent %d, the remote has %d, want %d", res.FilesSent, countRefs(t, remote), n)
	}
	if res := syncFilesOK(t, b, allWanted); res.FilesReceived != n || countRefs(t, b) != n {
		t.Errorf("received %d, B has %d, want %d", res.FilesReceived, countRefs(t, b), n)
	}
	res := syncFilesOK(t, b, allCleaned)
	if countRefs(t, remote) != 0 || countRefs(t, b) != 0 || len(res.Warnings) != 0 {
		t.Errorf("the remote has %d, B %d, want none; warnings %q", countRefs(t, remote), countRefs(t, b), res.Warnings)
	}
}

// Only what is still cleaned up right before the deletion goes.
func TestSyncAsksAgainBeforeDeleting(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	putFiles(t, a, 1)
	syncFilesOK(t, a, allWanted)
	for name, then := range map[string]func() (task.FileUses, error){
		"wanted":    allWanted,
		"unnamed":   usesOf(nil, nil),
		"unsettled": func() (task.FileUses, error) { return task.FileUses{Cleaned: pictures}, nil },
	} {
		asked := 0
		syncFilesOK(t, a, func() (task.FileUses, error) {
			if asked++; asked == 1 {
				return allCleaned()
			}
			return then()
		})
		if asked < 2 || countRefs(t, remote) != 1 || countRefs(t, a) != 1 {
			t.Errorf("%s: asked %d times; the remote has %d and A %d, want both to keep the file", name, asked, countRefs(t, remote), countRefs(t, a))
		}
	}
}

// A ref on the remote that came to point at something else is not deleted.
func TestSyncDeletesOnlyTheFileItListed(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	ref := fileRefPrefix + putFiles(t, a, 1)[0]
	syncFilesOK(t, a, allWanted)
	other := runGitIn(t, remote, "something else", "hash-object", "-w", "--stdin")
	asked := 0
	res := syncFilesOK(t, a, func() (task.FileUses, error) {
		if asked++; asked == 2 { // right before the deletion
			runGit(t, remote, "update-ref", ref, other)
		}
		return allCleaned()
	})
	if got := refOf(t, remote, ref); got != other {
		t.Errorf("the remote's ref is at %q, want %q", got, other)
	}
	if want := "files: origin refused to delete 1 file: [rejected] (stale info)"; !slices.Equal(res.Warnings, []string{want}) {
		t.Errorf("warnings = %q, want %q", res.Warnings, want)
	}
}

// The remote's board gained commits this sync has not seen: one may use the
// file again.
func TestSyncDeletesNothingWhenTheRemoteMovedOn(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	putFiles(t, a, 1)
	syncFilesOK(t, a, allWanted)
	syncOK(t, b)
	writeTask(t, a, "A2")
	pushed := sync.OnceFunc(func() {
		syncOK(t, b)
		writeTask(t, b, "B")
		syncOK(t, b)
	})
	res, err := Sync(a, SyncOptions{Stderr: io.Discard, FileUses: allCleaned, hooks: syncHooks{pushed: pushed}})
	ok(t, err)
	if countRefs(t, remote) != 1 || countRefs(t, a) != 1 || len(res.Warnings) != 0 {
		t.Errorf("the remote has %d and A %d, want both to keep the file; warnings %q", countRefs(t, remote), countRefs(t, a), res.Warnings)
	}
	syncFilesOK(t, a, allCleaned)
	if countRefs(t, remote) != 0 || countRefs(t, a) != 0 {
		t.Error("the next sync left the file")
	}
}

// Another clone deletes a file, cleaned up on the board it has, while this one sends
// the board that names it again.
func TestSyncSendsAgainWhatWasDeletedMeanwhile(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	hashes := putFiles(t, a, 2)
	syncFilesOK(t, a, allWanted)
	writeTask(t, a, "A2")
	pushed := sync.OnceFunc(func() { runGit(t, remote, "update-ref", "-d", fileRefPrefix+hashes[0]) })
	res, err := Sync(a, SyncOptions{Stderr: io.Discard, FileUses: allWanted, hooks: syncHooks{pushed: pushed}})
	ok(t, err)
	if countRefs(t, remote) != 2 || res.FilesSent != 1 || len(res.Warnings) != 0 {
		t.Errorf("the remote has %d files and %d were sent, want 2 and 1; warnings %q", countRefs(t, remote), res.FilesSent, res.Warnings)
	}
}

func TestSyncOffersARefusedFileOnce(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	putFiles(t, a, 1)
	hook := "#!/bin/sh\ncase $1 in refs/tasker/files/*) echo $1 >> offered; exit 1;; esac\n"
	ok(t, os.MkdirAll(filepath.Join(remote, "hooks"), 0o755))
	ok(t, os.WriteFile(filepath.Join(remote, "hooks", "update"), []byte(hook), 0o755))
	res := syncFilesOK(t, a, allWanted)
	offered, err := os.ReadFile(filepath.Join(remote, "offered"))
	ok(t, err)
	if n := strings.Count(string(offered), "\n"); n != 1 || res.FilesSent != 0 || len(res.Warnings) != 1 {
		t.Errorf("offered %d times and %d sent, want once and none; warnings %q", n, res.FilesSent, res.Warnings)
	}
}

// Between the last look at the remote and the deletion come other file steps,
// which may take long. A board that arrives there meanwhile may use the file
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
		{"with the file here alone", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			remote := newRemote(t)
			a, b := newClone(t, remote), newClone(t, remote)
			writeTask(t, a, "A")
			hash := putFiles(t, a, 1)[0]
			syncFilesOK(t, a, allWanted)
			syncOK(t, b)
			onRemote := 1
			if tc.only {
				runGit(t, remote, "update-ref", "-d", fileRefPrefix+hash)
				onRemote = 0
			}
			asked, moved := 0, ""
			res := syncFilesOK(t, a, func() (task.FileUses, error) {
				if asked++; asked == tc.during {
					writeTask(t, b, "B")
					syncOK(t, b)
					moved = refOf(t, remote, boardRefName)
				}
				return allCleaned()
			})
			if countRefs(t, remote) != onRemote || countRefs(t, a) != 1 || len(res.Warnings) != 0 {
				t.Errorf("the remote has %d and A %d, want %d and 1; warnings %q", countRefs(t, remote), countRefs(t, a), onRemote, res.Warnings)
			}
			if got := refOf(t, remote, boardRefName); moved == "" || got != moved {
				t.Errorf("the remote's board is at %q, want B's %q", got, moved)
			}
			syncFilesOK(t, a, allCleaned)
			if countRefs(t, remote) != 0 || countRefs(t, a) != 0 {
				t.Error("the next sync left the file")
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
	putFiles(t, a, 1)
	res := syncFilesOK(t, a, allWanted)
	wantSent(t, res, id)
	res = syncFilesOK(t, a, allCleaned)
	if countRefs(t, remote) != 1 || countRefs(t, a) != 1 {
		t.Errorf("the remote has %d and A %d, want both to keep the file", countRefs(t, remote), countRefs(t, a))
	}
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "files: ") {
		t.Errorf("warnings = %q, want one of files", res.Warnings)
	}
}

// objectFile is where dir has the object hash.
func objectFile(dir, hash string) string {
	return filepath.Join(dir, ".git", "objects", hash[:2], hash[2:])
}

// loseFile removes the data of a file from dir and leaves its ref.
func loseFile(t *testing.T, dir, hash string) (object string) {
	t.Helper()
	object = objectFile(dir, hash)
	ok(t, os.Chmod(object, 0o644)) // Windows does not remove a read-only file
	ok(t, os.Remove(object))
	return object
}

// git refuses to fetch while a ref's object is missing. The ref holds nothing,
// so it goes, and the file comes back from the remote.
func TestSyncReceivesPastALostFile(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	hashes := putFiles(t, a, 2)
	syncFilesOK(t, a, allWanted)
	syncOK(t, b)
	id := writeTask(t, b, "B")
	syncOK(t, b)
	loseFile(t, a, hashes[0])

	res := syncFilesOK(t, a, allWanted)
	wantReceived(t, res, id)
	if res.FilesReceived != 1 || countRefs(t, a) != 2 {
		t.Errorf("received %d files, A has %d, want 1 and 2", res.FilesReceived, countRefs(t, a))
	}
	if got := runGit(t, a, "cat-file", "blob", hashes[0]); got != "picture 0" {
		t.Errorf("the file reads %q", got)
	}
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "files: ") {
		t.Errorf("warnings = %q, want one of files", res.Warnings)
	}
}

// A damaged object of a file stops git too, from receiving and from sending.
// It is of no use to anybody: the file comes back from the remote, and what is
// left of the file goes to where git's own cleanup finds it.
func TestSyncPastADamagedFile(t *testing.T) {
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
				hashes := putFiles(t, a, 2)
				syncFilesOK(t, a, allWanted)
				syncOK(t, b)
				id := writeTask(t, b, "B")
				syncOK(t, b)
				file := loseFile(t, a, hashes[0])
				ok(t, os.WriteFile(file, []byte(content), 0o444))
				var sent []string
				if sends {
					sent = []string{writeTask(t, a, "A2")}
				}

				res := syncFilesOK(t, a, allWanted)
				if !slices.Equal(res.Received, []string{id}) || !slices.Equal(res.Sent, sent) {
					t.Errorf("received %v and sent %v, want %s and %v", res.Received, res.Sent, id, sent)
				}
				if got, want := refOf(t, remote, boardRefName), refOf(t, a, boardRefName); got != want {
					t.Errorf("the remote's board is at %s, A's at %s", got, want)
				}
				if res.FilesReceived != 1 || countRefs(t, a) != 2 {
					t.Errorf("received %d files, A has %d, want 1 and 2", res.FilesReceived, countRefs(t, a))
				}
				if got := runGit(t, a, "cat-file", "blob", hashes[0]); got != "picture 0" {
					t.Errorf("the file reads %q", got)
				}
				if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], hashes[0]+" is damaged") {
					t.Errorf("warnings = %q, want one that names the file", res.Warnings)
				}
				aside, err := os.ReadFile(filepath.Join(filepath.Dir(file), "tmp_obj_damaged_"+hashes[0][2:]))
				if err != nil || string(aside) != content {
					t.Errorf("the damaged file is not set aside: %q, %v", aside, err)
				}
			})
		}
	}
}

// An object that is here and cannot be reached may be the only copy of a
// file: its ref stays, and the board comes all the same.
func TestSyncKeepsAFileOutOfReach(t *testing.T) {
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

	// The file is alone in its folder: with an object of the board there the
	// board itself would be out of reach.
	used := map[string]bool{}
	for _, dir := range []string{a, remote} {
		for line := range strings.Lines(runGit(t, dir, "cat-file", "--batch-all-objects", "--batch-check=%(objectname)") + "\n") {
			used[line[:2]] = true
		}
	}
	file := ""
	for i := 0; file == "" || used[file[:2]]; i++ {
		file = runGitIn(t, a, fmt.Sprint("picture ", i), "hash-object", "--stdin")
		if !used[file[:2]] {
			runGitIn(t, a, fmt.Sprint("picture ", i), "hash-object", "-w", "--stdin")
		}
	}
	runGit(t, a, "update-ref", fileRefPrefix+file, file)
	folder := filepath.Dir(objectFile(a, file))
	ok(t, os.Chmod(folder, 0))
	reach := func() { ok(t, os.Chmod(folder, 0o755)) }
	t.Cleanup(reach)

	res := syncFilesOK(t, a, allWanted)
	wantReceived(t, res, id)
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, file+" is out of reach") }) {
		t.Errorf("warnings = %q, want one that names the file", res.Warnings)
	}
	reach()
	if got := refOf(t, a, fileRefPrefix+file); got != file {
		t.Errorf("the file's ref is at %q, want %q", got, file)
	}
	if res := syncFilesOK(t, a, allWanted); res.FilesSent != 1 || len(res.Warnings) != 0 {
		t.Errorf("sent %d files, want 1; warnings %q", res.FilesSent, res.Warnings)
	}
}

// A file git may not open says nothing of what is in it. git goes by the name
// that is there and refuses, so this board cannot come.
func TestSyncKeepsAFileItMayNotRead(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no file is unreadable here")
	}

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	hash := putFiles(t, a, 1)[0]
	syncFilesOK(t, a, allWanted)
	syncOK(t, b)
	writeTask(t, b, "B")
	syncOK(t, b)
	path := objectFile(a, hash)
	ok(t, os.Chmod(path, 0))
	if _, err := Sync(a, SyncOptions{Stderr: io.Discard, FileUses: allWanted}); err == nil {
		t.Error("the sync went past the file: update this test and the comment above it")
	}
	ok(t, os.Chmod(path, 0o444))
	if got := runGit(t, a, "cat-file", "blob", hash); got != "picture 0" || countRefs(t, a) != 1 {
		t.Errorf("the file reads %q, A has %d", got, countRefs(t, a))
	}
}

// packFile moves the file, a loose object of dir, into a pack of its own in
// the folder objects and returns the pack's path without its extension.
func packFile(t *testing.T, dir, objects, file string) (pack string) {
	t.Helper()
	ok(t, os.MkdirAll(filepath.Join(objects, "pack"), 0o755))
	base := filepath.Join(objects, "pack", "pack")
	pack = base + "-" + strings.TrimSpace(runGitIn(t, dir, file+"\n", "pack-objects", "-q", base))
	loseFile(t, dir, file)
	return pack
}

// unreadable takes away what may be read of path until the test ends, or until
// reach is called.
func unreadable(t *testing.T, path string) (reach func()) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("nothing is unreadable here")
	}
	info, err := os.Stat(path)
	ok(t, err)
	ok(t, os.Chmod(path, 0))
	reach = func() { ok(t, os.Chmod(path, info.Mode().Perm())) }
	t.Cleanup(reach)
	return reach
}

// git calls an object missing, and complains of nothing, when it cannot open
// the pack that has it. The pack may hold the only copy of the file.
func TestSyncKeepsAFileInAPackOutOfReach(t *testing.T) {
	t.Parallel()

	own := func(a string) string { return filepath.Join(a, ".git", "objects") }
	alternate := func(lines ...string) func(*testing.T, string) string {
		return func(t *testing.T, a string) string {
			// The last folder is an alternate of the one before it, and so on.
			objects := own(a)
			for _, line := range lines {
				ok(t, os.MkdirAll(filepath.Join(objects, "info"), 0o755))
				ok(t, os.WriteFile(filepath.Join(objects, "info", "alternates"),
					[]byte("# a comment\n\n"+strings.ReplaceAll(line, "DIR", a)+"\n"), 0o644))
				if objects = strings.ReplaceAll(line, "DIR", a); !filepath.IsAbs(objects) {
					objects = filepath.Join(own(a), objects)
				}
				ok(t, os.MkdirAll(objects, 0o755))
			}
			return objects
		}
	}
	for _, c := range []struct {
		name    string
		objects func(t *testing.T, a string) string // where the pack is
		block   func(pack string) string            // what cannot be read
	}{
		{"pack", nil, func(pack string) string { return pack + ".pack" }},
		{"idx", nil, func(pack string) string { return pack + ".idx" }},
		{"folder", nil, filepath.Dir},
		{"pack of an alternate", alternate("DIR/other"), func(pack string) string { return pack + ".pack" }},
		{"idx of a relative alternate", alternate("../../other"), func(pack string) string { return pack + ".idx" }},
		{"idx of an alternate's alternate", alternate("DIR/other", "DIR/third"), func(pack string) string { return pack + ".idx" }},
		{"alternates", alternate("DIR/other"), func(pack string) string {
			return filepath.Join(filepath.Dir(pack), "..", "..", ".git", "objects", "info", "alternates")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			remote := newRemote(t)
			a, b := newClone(t, remote), newClone(t, remote)
			writeTask(t, a, "A")
			syncOK(t, a)
			syncOK(t, b)
			id := writeTask(t, b, "B")
			syncOK(t, b)
			file := putFiles(t, a, 1)[0]
			objects := own(a)
			if c.objects != nil {
				objects = c.objects(t, a)
			}
			reach := unreadable(t, c.block(packFile(t, a, objects, file)))

			res := syncFilesOK(t, a, allWanted)
			wantReceived(t, res, id)
			if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, file+" is out of reach: ") }) {
				t.Errorf("warnings = %q, want one that names the file", res.Warnings)
			}
			reach()
			if got := refOf(t, a, fileRefPrefix+file); got != file {
				t.Fatalf("the file's ref is at %q, want %q", got, file)
			}
			if res := syncFilesOK(t, a, allWanted); res.FilesSent != 1 || len(res.Warnings) != 0 {
				t.Errorf("sent %d files, want 1; warnings %q", res.FilesSent, res.Warnings)
			}
		})
	}
}

// A pack without its index has data that git does not see.
func TestSyncKeepsAFileInAPackWithoutItsIndex(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	file := putFiles(t, a, 1)[0]
	idx := packFile(t, a, filepath.Join(a, ".git", "objects"), file) + ".idx"
	ok(t, os.Rename(idx, idx+".away"))
	syncFilesOK(t, a, allWanted)
	if got := refOf(t, a, fileRefPrefix+file); got != file {
		t.Errorf("the file's ref is at %q, want %q", got, file)
	}
}

// After a git gc one pack has the board and the files. Whether the board can
// come without it is git's business; the ref of a file never sent stays, and
// an error tells of it.
func TestSyncKeepsAFileWhenTheOnlyPackIsOutOfReach(t *testing.T) {
	t.Parallel()
	for _, ext := range []string{".pack", ".idx"} {
		for _, noPrompt := range []bool{false, true} {
			t.Run(fmt.Sprint(ext, " no prompt ", noPrompt), func(t *testing.T) {
				t.Parallel()

				remote := newRemote(t)
				a, b := newClone(t, remote), newClone(t, remote)
				writeTask(t, a, "A")
				syncOK(t, a)
				syncOK(t, b)
				writeTask(t, b, "B")
				syncOK(t, b)
				file := putFiles(t, a, 1)[0]
				runGit(t, a, "gc", "-q", "--prune=now")
				packs, err := filepath.Glob(filepath.Join(a, ".git", "objects", "pack", "*"+ext))
				ok(t, err)
				if len(packs) != 1 {
					t.Fatalf("packs = %q, want one", packs)
				}
				reach := unreadable(t, packs[0])

				res, err := Sync(a, SyncOptions{Stderr: io.Discard, NoPrompt: noPrompt, FileUses: allWanted})
				said := strings.Join(res.Warnings, "\n")
				if err != nil {
					said = err.Error()
				}
				if !strings.Contains(said, "files: the data of file "+file+" is out of reach: ") {
					t.Errorf("the sync says %q (error %v), want the file named", said, err)
				}
				reach()
				if got := refOf(t, a, fileRefPrefix+file); got != file {
					t.Errorf("the file's ref is at %q, want %q", got, file)
				}
				if res := syncFilesOK(t, a, allWanted); res.FilesSent != 1 {
					t.Errorf("sent %d files, want 1", res.FilesSent)
				}
			})
		}
	}
}

// The ref of a lost file goes before the board is fetched again. When that
// fails too, the error is all there is to tell of it.
func TestSyncThatFailsTellsOfDroppedFileRefs(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	writeTask(t, b, "B")
	syncOK(t, b)
	file := putFiles(t, a, 1)[0]
	loseFile(t, a, file)
	// Another broken ref, which stays and stops the second fetch.
	lost := strings.TrimSpace(runGitIn(t, a, "lost", "hash-object", "-w", "--stdin"))
	runGit(t, a, "update-ref", "refs/other/lost", lost)
	loseFile(t, a, lost)

	_, err := Sync(a, SyncOptions{Stderr: io.Discard, FileUses: allWanted})
	if err == nil {
		t.Fatal("the sync went past the other broken ref")
	}
	files, git, found := strings.Cut(err.Error(), "; git fetch origin: ")
	if !found || !strings.HasPrefix(files, "tasker: files: the data of 1 file was missing here") || git == "" {
		t.Errorf("error = %q, want the file and then git's reason", err)
	}
	if countRefs(t, a) != 0 {
		t.Error("the ref of the lost file is still there")
	}
}

// So it is when the board comes and a later step fails.
func TestSyncThatFailsLaterTellsOfDroppedFileRefs(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	writeTask(t, b, "B")
	syncOK(t, b)
	writeTask(t, a, "A2")
	loseFile(t, a, putFiles(t, a, 1)[0])
	ok(t, os.MkdirAll(filepath.Join(remote, "hooks"), 0o755))
	ok(t, os.WriteFile(filepath.Join(remote, "hooks", "pre-receive"), []byte("#!/bin/sh\nexit 1\n"), 0o755))

	_, err := Sync(a, SyncOptions{Stderr: io.Discard, FileUses: allWanted})
	if err == nil {
		t.Fatal("the sync went past the hook")
	}
	if n := strings.Count(err.Error(), "files: the data of 1 file was missing here"); n != 1 {
		t.Errorf("error = %q, want it to tell of the file once", err)
	}
}

// Any other broken ref stays, and the sync fails as git does.
func TestSyncDropsNoOtherBrokenRef(t *testing.T) {
	t.Parallel()

	lost := strings.Repeat("b", 40)
	for _, tc := range []struct {
		name  string
		spoil func(t *testing.T, dir, file string) (ref string)
	}{
		{"misnamed", func(t *testing.T, dir, _ string) string { return fileRefPrefix + strings.Repeat("a", 40) }},
		{"elsewhere", func(t *testing.T, dir, _ string) string { return "refs/heads/" + lost }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			remote := newRemote(t)
			a, b := newClone(t, remote), newClone(t, remote)
			writeTask(t, a, "A")
			file := putFiles(t, a, 1)[0]
			syncFilesOK(t, a, allWanted)
			syncOK(t, b)
			writeTask(t, b, "B")
			syncOK(t, b)
			if ref := tc.spoil(t, a, file); ref != "" {
				file := filepath.Join(a, ".git", filepath.FromSlash(ref))
				ok(t, os.MkdirAll(filepath.Dir(file), 0o755))
				ok(t, os.WriteFile(file, []byte(lost+"\n"), 0o644))
			}
			names := func() string { return runGit(t, a, "for-each-ref", "--format=%(refname) %(objectname)") }
			before := names()
			_, err := Sync(a, SyncOptions{Stderr: io.Discard, FileUses: allWanted})
			if err == nil || !strings.HasPrefix(err.Error(), "tasker: git fetch origin: ") {
				t.Errorf("err = %v, want git's failure to fetch", err)
			}
			if got := names(); got != before {
				t.Errorf("refs are\n%s\nwant\n%s", got, before)
			}
		})
	}
}

// Refs in the files' place that are no files: a commit under its own hash,
// and a ref not named by what it points at.
func TestSyncLeavesRefsThatAreNoFiles(t *testing.T) {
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
		runGit(t, remote, "update-ref", fileRefPrefix+name, at)
	}
	before := refsUnder(t, remote, fileRefPrefix)
	named := map[string]bool{known: true, unknown: true, misnamed: true}

	res := syncFilesOK(t, a, usesOf(named, nil))
	if got := refsUnder(t, a, fileRefPrefix); got != "" || res.FilesReceived != 0 {
		t.Errorf("A has %q and counts %d files, want none", got, res.FilesReceived)
	}
	syncFilesOK(t, a, usesOf(nil, named))
	if got := refsUnder(t, remote, fileRefPrefix); got != before {
		t.Errorf("the remote has\n%s\nwant\n%s", got, before)
	}
}

// A ref here that has a file's name and is no file is not overwritten.
func TestSyncKeepsAForeignRefOfTheSameName(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	hash := putFiles(t, remote, 1)[0]
	other := runGitIn(t, a, "something else", "hash-object", "-w", "--stdin")
	runGit(t, a, "update-ref", fileRefPrefix+hash, other)
	if res := syncFilesOK(t, a, allWanted); res.FilesReceived != 0 {
		t.Errorf("received %d files", res.FilesReceived)
	}
	if got := refOf(t, a, fileRefPrefix+hash); got != other {
		t.Errorf("the ref points at %s, want %s as before", got, other)
	}
}

// A file ref whose data is gone does not keep the board from going.
func TestSyncSendsTheBoardPastABrokenFileRef(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	id := writeTask(t, a, "A")
	lost := strings.Repeat("b", 40)
	ref := filepath.Join(a, ".git", filepath.FromSlash(fileRefPrefix+lost))
	ok(t, os.MkdirAll(filepath.Dir(ref), 0o755))
	ok(t, os.WriteFile(ref, []byte(lost+"\n"), 0o644))
	res := syncFilesOK(t, a, allWanted)
	wantSent(t, res, id)
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "files: the data of 1 file was missing here") {
		t.Errorf("warnings = %q, want one of files", res.Warnings)
	}
}

func TestSyncFileUsesFailureIsAWarning(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	id := writeTask(t, a, "A")
	putFiles(t, a, 1)
	res := syncFilesOK(t, a, func() (task.FileUses, error) {
		return task.FileUses{}, errors.New("tasker: no\x1b[31m\nboard")
	})
	wantSent(t, res, id)
	if want := []string{"files: no[31m board"}; !slices.Equal(res.Warnings, want) {
		t.Errorf("warnings = %q, want %q", res.Warnings, want)
	}
	if countRefs(t, a) != 1 || countRefs(t, remote) != 0 {
		t.Error("files moved without an answer")
	}
}

func TestSyncInterruptedAmongFiles(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	putFiles(t, a, 1)
	stopWhenAsked := func() error {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_, err := Sync(a, SyncOptions{Stderr: io.Discard, Context: ctx,
			FileUses: func() (task.FileUses, error) {
				cancel()
				return allCleaned()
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
	syncFilesOK(t, a, allWanted)
	if err := stopWhenAsked(); !errors.Is(err, ErrSyncInterrupted) {
		t.Errorf("err = %v, want ErrSyncInterrupted", err)
	}
	if countRefs(t, a) != 1 || countRefs(t, remote) != 1 {
		t.Error("a file was deleted after the interrupt")
	}
}

// What moved before the sync failed is said, files alone included.
func TestSyncFilesSentThenBoardRefusedIsPartial(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	hook := filepath.Join(remote, "hooks", "update")
	ok(t, os.MkdirAll(filepath.Dir(hook), 0o755))
	ok(t, os.WriteFile(hook, []byte("#!/bin/sh\ncase \"$1\" in refs/tasker/data) exit 1;; esac\n"), 0o755))
	a := newClone(t, remote)
	writeTask(t, a, "A")
	putFiles(t, a, 1)
	_, err := Sync(a, SyncOptions{Stderr: io.Discard, FileUses: allWanted})
	var p *PartialSyncError
	if !errors.As(err, &p) || p.Result.FilesSent != 1 || p.Result.Landed {
		t.Fatalf("err = %#v, want a PartialSyncError with one file", err)
	}
}

// fileLabel is a ticket's record of the file hash, added at the Unix time added.
func fileLabel(number int, hash string, added int64, name string) string {
	return task.File{Number: number, Hash: hash, Format: "png", Width: 2, Height: 3, Bytes: 4, Added: time.Unix(added, 0), Name: name}.Label()
}

// markLabel says that the record of hash added at added was cleaned up.
func markLabel(hash string, added int64) string {
	return task.CleanedMark{Hash: hash, Added: time.Unix(added, 0), When: time.Unix(added+7200, 0)}.Label()
}

// syncBoard syncs dir as its board says, without a warning.
func syncBoard(t *testing.T, dir string) SyncResult {
	t.Helper()
	return syncBoardWith(t, dir, syncHooks{})
}

func syncBoardWith(t *testing.T, dir string, hooks syncHooks) SyncResult {
	t.Helper()
	res, err := Sync(dir, SyncOptions{Stderr: io.Discard, hooks: hooks, FileUses: func() (task.FileUses, error) {
		r, err := Open(dir)
		if err != nil {
			return task.FileUses{}, err
		}
		defer func() { _ = r.Close() }()
		return r.FileUses()
	}})
	ok(t, err)
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %q, want none", res.Warnings)
	}
	return res
}

// change opens the board in dir for do.
func change(t *testing.T, dir string, do func(r *Repo)) {
	t.Helper()
	r, err := Open(dir)
	ok(t, err)
	do(r)
	ok(t, r.Close())
}

// addedAt is when the file of sharedFile was put on its ticket.
const addedAt = 1798639200

// fileRepos is a remote and two clones with one ticket, id, and its file.
type fileRepos struct{ remote, a, b, id, hash string }

func sharedFile(t *testing.T) fileRepos {
	t.Helper()
	s := fileRepos{remote: newRemote(t)}
	s.a, s.b = newClone(t, s.remote), newClone(t, s.remote)
	change(t, s.a, func(r *Repo) {
		s.hash = storeFile(t, r, "picture")
		s.id = create(t, r, "A", fileLabel(1, s.hash, addedAt, "a.png"))
	})
	syncBoard(t, s.a)
	syncBoard(t, s.b)
	s.want(t, "shared", true)
	return s
}

// mark says in dir that the shared file was cleaned up.
func (s fileRepos) mark(t *testing.T, dir string) {
	t.Helper()
	change(t, dir, func(r *Repo) { ok(t, r.SetLabels(s.id, []string{markLabel(s.hash, addedAt)}, nil)) })
}

// want checks that all three places have the file, or none does.
func (s fileRepos) want(t *testing.T, when string, held bool) {
	t.Helper()
	for where, dir := range map[string]string{"the remote": s.remote, "A": s.a, "B": s.b} {
		if got := refOf(t, dir, fileRefPrefix+s.hash) != ""; got != held {
			t.Errorf("%s: %s holds the file: %v, want %v", when, where, got, held)
		}
	}
}

// inBothOrders runs test with the clones syncing in turn, either one first.
func inBothOrders(t *testing.T, test func(t *testing.T, s fileRepos, syncAll func())) {
	t.Helper()
	for _, first := range []string{"A", "B"} {
		t.Run(first+" first", func(t *testing.T) {
			t.Parallel()
			s := sharedFile(t)
			order := []string{s.a, s.b, s.a, s.b}
			if first == "B" {
				order = []string{s.b, s.a, s.b, s.a}
			}
			test(t, s, func() {
				for _, dir := range order {
					syncBoard(t, dir)
				}
			})
		})
	}
}

// closedAt closes a task as if at the time at.
func closedAt(t *testing.T, r *Repo, id string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	author, err := r.author()
	ok(t, err)
	cached, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	ok(t, err)
	_, err = cached.CloseRaw(author, at.Unix(), nil)
	ok(t, err)
	ok(t, cached.Commit(ctx))
}

func TestSyncKeepsAClosedTicketsFile(t *testing.T) {
	t.Parallel()

	s := sharedFile(t)
	change(t, s.a, func(r *Repo) { closedAt(t, r, s.id, time.Now().Add(-400*24*time.Hour)) })
	for _, dir := range []string{s.a, s.b, s.a} {
		syncBoard(t, dir)
	}
	s.want(t, "closed long ago", true)
	c := newClone(t, s.remote)
	if res := syncBoard(t, c); res.FilesReceived != 1 || refOf(t, c, fileRefPrefix+s.hash) == "" {
		t.Errorf("a new clone received %d files, want the one", res.FilesReceived)
	}
}

func TestSyncDeletesACleanedFile(t *testing.T) {
	t.Parallel()

	inBothOrders(t, func(t *testing.T, s fileRepos, syncAll func()) {
		kept := ""
		change(t, s.a, func(r *Repo) {
			kept = storeFile(t, r, "another")
			create(t, r, "Another", fileLabel(1, kept, addedAt, "b.png"))
		})
		s.mark(t, s.a)
		syncAll()
		s.want(t, "cleaned up", false)
		s.hash = kept
		s.want(t, "another ticket's", true)
	})
}

// The mark is a label of its own, so what another clone does to the record
// meanwhile does not undo it.
func TestSyncCleanedAgainstRename(t *testing.T) {
	t.Parallel()

	inBothOrders(t, func(t *testing.T, s fileRepos, syncAll func()) {
		change(t, s.a, func(r *Repo) { ok(t, r.SetClosed(s.id, true)) })
		syncBoard(t, s.a)
		syncBoard(t, s.b)
		s.mark(t, s.a)
		change(t, s.b, func(r *Repo) {
			ok(t, r.SetLabels(s.id, []string{fileLabel(7, s.hash, addedAt, "new.png")}, []string{fileLabel(1, s.hash, addedAt, "a.png")}))
			ok(t, r.SetClosed(s.id, false))
		})
		syncAll()
		s.want(t, "renamed meanwhile", false)
	})
}

// A mark made without seeing a record does not cover it, whatever the clocks.
func TestSyncCleanedAgainstAttach(t *testing.T) {
	t.Parallel()

	// attachAgain puts the content on the ticket in dir, whose clock is ahead.
	attachAgain := func(t *testing.T, s fileRepos, dir string, ahead time.Duration) {
		t.Helper()
		change(t, dir, func(r *Repo) {
			storeFile(t, r, "picture")
			snaps, _, err := r.Snapshots()
			ok(t, err)
			added := task.NewBoard(snaps).Tasks[s.id].NextAdded(s.hash, time.Unix(addedAt, 0).Add(ahead))
			ok(t, r.SetLabels(s.id, []string{fileLabel(2, s.hash, added.Unix(), "again.png")}, nil))
		})
	}
	for name, ahead := range map[string]time.Duration{"clock behind": -time.Hour, "same clock": 0, "clock ahead": time.Hour} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inBothOrders(t, func(t *testing.T, s fileRepos, syncAll func()) {
				attachAgain(t, s, s.b, ahead)
				s.mark(t, s.a)
				syncAll()
				s.want(t, "attached meanwhile", true)
			})
		})
	}
	// Nor did B see the record that the mark was made for.
	for name, ahead := range map[string]time.Duration{"clock behind, unseen": -time.Hour, "clock ahead, unseen": time.Hour} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inBothOrders(t, func(t *testing.T, s fileRepos, syncAll func()) {
				record := fileLabel(1, s.hash, addedAt, "a.png")
				change(t, s.a, func(r *Repo) { s.id = create(t, r, "Shared without a file") })
				syncBoard(t, s.a)
				syncBoard(t, s.b)
				change(t, s.a, func(r *Repo) {
					// The first ticket's use would keep the file.
					snaps, _, err := r.Snapshots()
					ok(t, err)
					for _, snap := range snaps {
						if slices.Contains(snap.Labels, record) {
							ok(t, r.SetLabels(snap.ID, []string{markLabel(s.hash, addedAt)}, nil))
						}
					}
					ok(t, r.SetLabels(s.id, []string{record}, nil))
				})
				attachAgain(t, s, s.b, ahead)
				s.mark(t, s.a)
				syncAll()
				s.want(t, "attached meanwhile, unseen", true)
			})
		})
	}
}

// Another ticket's use keeps the file too.
func TestSyncKeepsAFileCleanedOnOneTicket(t *testing.T) {
	t.Parallel()

	inBothOrders(t, func(t *testing.T, s fileRepos, syncAll func()) {
		change(t, s.b, func(r *Repo) { create(t, r, "B", fileLabel(1, s.hash, addedAt-100, "b.png")) })
		s.mark(t, s.a)
		syncAll()
		s.want(t, "on another ticket", true)
	})
}

// What the board here says once it was pushed is not published yet: the
// remote's board may still want the file.
func TestSyncDeletesNothingByAnUnpublishedChange(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ before, add, remove func(s fileRepos) []string }{
		"a record removed": {
			before: func(s fileRepos) []string {
				return []string{markLabel(s.hash, addedAt), fileLabel(2, s.hash, addedAt+9, "again.png")}
			},
			remove: func(s fileRepos) []string { return []string{fileLabel(2, s.hash, addedAt+9, "again.png")} },
		},
		"a mark written": {
			add: func(s fileRepos) []string { return []string{markLabel(s.hash, addedAt)} },
		},
	} {
		labels := func(s fileRepos, of func(s fileRepos) []string) []string {
			if of == nil {
				return nil
			}
			return of(s)
		}
		for _, undone := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, undone %v", name, undone), func(t *testing.T) {
				t.Parallel()
				s := sharedFile(t)
				change(t, s.a, func(r *Repo) {
					ok(t, r.SetLabels(s.id, labels(s, tc.before), nil))
					create(t, r, "To push")
				})
				add, remove := labels(s, tc.add), labels(s, tc.remove)
				syncBoardWith(t, s.a, syncHooks{pushed: sync.OnceFunc(func() {
					change(t, s.a, func(r *Repo) { ok(t, r.SetLabels(s.id, add, remove)) })
				})})
				s.want(t, "changed after the push", true)
				if undone {
					change(t, s.a, func(r *Repo) { ok(t, r.SetLabels(s.id, remove, add)) })
				}
				for _, dir := range []string{s.a, s.b} {
					syncBoard(t, dir)
				}
				s.want(t, "synced again", undone)
			})
		}
	}
}

// The board read right before a deletion must be the published one, and not
// one that comes or goes while it is read.
func TestSyncDeletesOnlyByThePublishedBoard(t *testing.T) {
	t.Parallel()

	for name, movesAt := range map[string][]int{"moves on while read": {2}, "comes back while read": {1, 2}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			remote := newRemote(t)
			a := newClone(t, remote)
			writeTask(t, a, "A")
			putFiles(t, a, 1)
			syncFilesOK(t, a, allWanted)
			published := refOf(t, a, boardRefName)
			next := runGit(t, a, "commit-tree", published+"^{tree}", "-p", published, "-m", "next")
			asked := 0
			syncFilesOK(t, a, func() (task.FileUses, error) {
				if asked++; slices.Contains(movesAt, asked) {
					to := next
					if refOf(t, a, boardRefName) == next {
						to = published
					}
					runGit(t, a, "update-ref", boardRefName, to)
				}
				return allCleaned()
			})
			if asked < movesAt[0] || countRefs(t, remote) != 1 || countRefs(t, a) != 1 {
				t.Errorf("asked %d times; the remote has %d and A %d, want both to keep the file", asked, countRefs(t, remote), countRefs(t, a))
			}
		})
	}
}

// An attach can land whole between the last look at the board and the deletion.
func TestSyncKeepsAFileAttachedRightBeforeItsRefGoes(t *testing.T) {
	t.Parallel()

	s := sharedFile(t)
	s.mark(t, s.a)
	syncBoardWith(t, s.a, syncHooks{dropping: sync.OnceFunc(func() {
		change(t, s.a, func(r *Repo) {
			ok(t, r.SetLabels(s.id, []string{fileLabel(2, s.hash, addedAt+9, "again.png")}, nil))
			ok(t, r.HoldFile(s.hash))
		})
	})})
	if refOf(t, s.a, fileRefPrefix+s.hash) == "" {
		t.Error("the file attached meanwhile is gone")
	}
	syncBoard(t, s.a)
	syncBoard(t, s.b)
	s.want(t, "attached again", true)
}

func TestSyncLeavesUnnamedFiles(t *testing.T) {
	t.Parallel()

	s := sharedFile(t)
	put := func(dir, data string) (ref string) {
		hash := runGitIn(t, dir, data, "hash-object", "-w", "--stdin")
		runGit(t, dir, "update-ref", fileRefPrefix+hash, hash)
		return fileRefPrefix + hash
	}
	mine, theirs := put(s.a, "mine"), put(s.remote, "theirs")
	change(t, s.a, func(r *Repo) {
		ok(t, r.SetLabels(s.id, nil, []string{fileLabel(1, s.hash, addedAt, "a.png")}))
	})
	for _, dir := range []string{s.a, s.b, s.a} {
		if res := syncBoard(t, dir); res.FilesSent+res.FilesReceived != 0 {
			t.Errorf("%d files sent and %d received, want none", res.FilesSent, res.FilesReceived)
		}
	}
	s.want(t, "taken off its ticket", true)
	if refOf(t, s.a, mine) == "" || refOf(t, s.remote, mine) != "" {
		t.Error("the file here alone was sent or deleted")
	}
	if refOf(t, s.remote, theirs) == "" || refOf(t, s.a, theirs) != "" {
		t.Error("the file on the remote alone was fetched or deleted")
	}
}

// A ticket that cannot be read may name any file.
func TestSyncDeletesNothingUnsettled(t *testing.T) {
	t.Parallel()

	s := sharedFile(t)
	other := writeTask(t, s.a, "Other")
	syncBoard(t, s.a)
	syncBoard(t, s.b)
	s.mark(t, s.a)
	restore := testrepo.MakeNewer(t, s.a, other)
	for _, dir := range []string{s.a, s.b, s.a} {
		syncBoard(t, dir)
	}
	s.want(t, "with a newer ticket", true)
	restore()
	syncBoard(t, s.a)
	if refOf(t, s.a, fileRefPrefix+s.hash) != "" {
		t.Error("the file is still here once all can be read")
	}
}

func TestFileUses(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	uses := func(when string, wanted, cleaned, settled bool) {
		t.Helper()
		got, err := r.FileUses()
		ok(t, err)
		h := strings.Repeat("a", 40)
		if got.Wanted[h] != wanted || got.Cleaned[h] != cleaned || got.Settled != settled {
			t.Errorf("%s: %+v, want wanted %v, cleaned %v, settled %v", when, got, wanted, cleaned, settled)
		}
	}
	uses("no board", false, false, true)
	record := fileLabel(1, strings.Repeat("a", 40), addedAt, "a.png")
	id := create(t, r, "A", record)
	uses("named", true, false, true)
	ok(t, r.SetLabels(id, []string{markLabel(strings.Repeat("a", 40), addedAt)}, nil))
	uses("marked", false, true, true)
	// A write that lands meanwhile may use the file again.
	r.duringFileUses = func() { create(t, r, "B", record) }
	uses("read while the board moved", false, true, false)
	r.duringFileUses = nil
	uses("read again", true, false, true)
}

// A board that lands on the remote while the push deletes there may use the
// file again: this clone keeps its copy, and its next sync sends it.
func TestSyncKeepsItsCopyWhenTheBoardThereMoves(t *testing.T) {
	t.Parallel()

	s := sharedFile(t)
	s.mark(t, s.a)
	syncBoardWith(t, s.a, syncHooks{pushed: sync.OnceFunc(func() {
		// B uses the file again on top of the board just sent, and is not
		// heard of afterwards.
		runGit(t, s.b, "fetch", "--no-write-fetch-head", "origin", "+"+boardRefName+":"+boardRefName)
		change(t, s.b, func(r *Repo) {
			ok(t, r.SetLabels(s.id, []string{fileLabel(2, s.hash, addedAt+9, "again.png")}, nil))
		})
		runGit(t, s.b, "push", "origin", boardRefName+":refs/heads/next")
		moveDuringPush(t, s.remote, refOf(t, s.b, boardRefName))
	})})
	if refOf(t, s.remote, boardRefName) != refOf(t, s.b, boardRefName) || refOf(t, s.remote, fileRefPrefix+s.hash) != "" {
		t.Fatal("the board there did not move during the deletion")
	}
	if refOf(t, s.a, fileRefPrefix+s.hash) == "" {
		t.Error("A deleted its copy")
	}
	syncBoard(t, s.a)
	s.want(t, "synced again", true)
}

// The deletion there went well, so that the remote is out of reach after it
// is no warning. The copy here goes with a later sync.
func TestSyncKeepsItsCopyWhenTheRemoteIsLost(t *testing.T) {
	t.Parallel()

	s := sharedFile(t)
	s.mark(t, s.a)
	loseRemoteAfterPush(t, s.remote)
	syncBoard(t, s.a)
	ok(t, os.Rename(filepath.Join(s.remote, "HEAD-away"), filepath.Join(s.remote, "HEAD")))
	if refOf(t, s.remote, fileRefPrefix+s.hash) != "" || refOf(t, s.a, fileRefPrefix+s.hash) == "" {
		t.Error("want the file gone there and still here")
	}
	syncBoard(t, s.a)
	syncBoard(t, s.b)
	s.want(t, "synced again", false)
}

// damageFile cuts the object of a file short. git still finds it, and fails
// only when it reads all of it.
func damageFile(t *testing.T, dir, hash string) {
	t.Helper()
	file := objectFile(dir, hash)
	data, err := os.ReadFile(file)
	ok(t, err)
	ok(t, os.Chmod(file, 0o644))
	ok(t, os.WriteFile(file, data[:len(data)-8], 0o644))
}

// A file that was never sent and is damaged here holds no other file back,
// and the remote is not blamed for it.
func TestSyncSendsPastADamagedFile(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	var bad, good, id string
	change(t, a, func(r *Repo) {
		bad, good = storeFile(t, r, strings.Repeat("bad picture ", 50)), storeFile(t, r, "good picture")
		id = create(t, r, "A", "t:alias:k2", fileLabel(1, good, addedAt, "good.png"), fileLabel(2, bad, addedAt, "bad.png"))
	})
	damageFile(t, a, bad)
	uses := func() (uses task.FileUses, err error) {
		change(t, a, func(r *Repo) { uses, err = r.FileUses() })
		return uses, err
	}

	res := syncFilesOK(t, a, uses)
	if res.FilesSent != 1 || refOf(t, remote, fileRefPrefix+good) == "" {
		t.Errorf("sent %d files, want the good one", res.FilesSent)
	}
	want := "files: file 2 of k2/" + id[:7] + " is damaged here and was not sent: attach it again (" + bad + ")"
	if !slices.Equal(res.Warnings, []string{want}) {
		t.Errorf("warnings = %q\nwant %q", res.Warnings, want)
	}

	// Attached again it is written anew, and goes.
	change(t, a, func(r *Repo) { storeFile(t, r, strings.Repeat("bad picture ", 50)) })
	if res := syncFilesOK(t, a, uses); res.FilesSent != 1 || len(res.Warnings) != 0 {
		t.Errorf("sent %d files, want 1; warnings %q", res.FilesSent, res.Warnings)
	}
}

// One file out of reach is named, and the others are sent, fetched and deleted.
func TestSyncMovesOtherFilesPastOneOutOfReach(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	hashes := putFiles(t, a, 3)
	runGit(t, a, "push", "-q", "origin", hashes[2]+":"+fileRefPrefix+hashes[2])
	syncOK(t, b)
	fromB := runGitIn(t, b, "of B", "hash-object", "-w", "--stdin")
	runGit(t, b, "push", "-q", "origin", fromB+":"+fileRefPrefix+fromB)
	reach := unreadable(t, packFile(t, a, filepath.Join(a, ".git", "objects"), hashes[0])+".pack")

	res := syncFilesOK(t, a, usesOf(map[string]bool{hashes[0]: true, hashes[1]: true, fromB: true}, map[string]bool{hashes[2]: true}))
	if res.FilesSent != 1 || res.FilesReceived != 1 || refOf(t, remote, fileRefPrefix+hashes[2]) != "" {
		t.Errorf("sent %d and received %d files, want 1 and 1; the remote has the cleaned file: %v",
			res.FilesSent, res.FilesReceived, refOf(t, remote, fileRefPrefix+hashes[2]) != "")
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], hashes[0]+" is out of reach: ") {
		t.Errorf("warnings = %q, want one that names the file", res.Warnings)
	}
	reach()
	if got := refOf(t, a, fileRefPrefix+hashes[0]); got != hashes[0] {
		t.Errorf("the file's ref is at %q, want %q", got, hashes[0])
	}
}

// Files the remote does not let go of keep no other from being deleted, and
// only they are counted.
func TestSyncDeletesPastRefusedFiles(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	hashes := putFiles(t, a, 6)
	syncFilesOK(t, a, allWanted)
	hook := "#!/bin/sh\ncase $1 in *" + hashes[1] + "|*" + hashes[4] + ") exit 1;; esac\n"
	ok(t, os.MkdirAll(filepath.Join(remote, "hooks"), 0o755))
	ok(t, os.WriteFile(filepath.Join(remote, "hooks", "update"), []byte(hook), 0o755))

	res := syncFilesOK(t, a, allCleaned)
	if n := countRefs(t, remote); n != 2 {
		t.Errorf("the remote has %d files, want the 2 it refused to delete", n)
	}
	if want := []string{"files: origin refused to delete 2 files: [remote rejected] (hook declined)"}; !slices.Equal(res.Warnings, want) {
		t.Errorf("warnings = %q, want %q", res.Warnings, want)
	}
	if n := countRefs(t, a); n != 0 {
		t.Errorf("A has %d files, want none", n)
	}
}

// A remote that refuses every deletion is asked once.
func TestSyncOffersRefusedDeletionsOnce(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	putFiles(t, a, 3)
	syncFilesOK(t, a, allWanted)
	ok(t, os.MkdirAll(filepath.Join(remote, "hooks"), 0o755))
	ok(t, os.WriteFile(filepath.Join(remote, "hooks", "pre-receive"), []byte("#!/bin/sh\necho x >> asked\nexit 1\n"), 0o755))
	res := syncFilesOK(t, a, allCleaned)
	asked, err := os.ReadFile(filepath.Join(remote, "asked"))
	ok(t, err)
	if n := strings.Count(string(asked), "x"); n != 1 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "delete 3 files") {
		t.Errorf("asked %d times, want once; warnings %q", n, res.Warnings)
	}
}

// A link that leads nowhere hides what was behind it: that is no word that the
// file is gone.
func TestSyncKeepsAFileBehindADanglingLink(t *testing.T) {
	t.Parallel()

	for name, folder := range map[string]func(objects, file string) string{
		"packs":         func(objects, _ string) string { return filepath.Join(objects, "pack") },
		"loose objects": func(objects, file string) string { return filepath.Join(objects, file[:2]) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			remote := newRemote(t)
			a := newClone(t, remote)
			writeTask(t, a, "A")
			syncOK(t, a)
			file := putFiles(t, a, 1)[0]
			objects := filepath.Join(a, ".git", "objects")
			if name == "packs" {
				packFile(t, a, objects, file)
			}
			link := folder(objects, file)
			away := filepath.Join(t.TempDir(), "away")
			ok(t, os.Rename(link, away))
			if err := os.Symlink(away+"-not-mounted", link); err != nil {
				t.Skip("no links here: ", err)
			}
			res := syncFilesOK(t, a, allWanted)
			if got := refOf(t, a, fileRefPrefix+file); got != file {
				t.Errorf("the file's ref is at %q, want %q", got, file)
			}
			if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], file+" is out of reach: ") {
				t.Errorf("warnings = %q, want one that names the file", res.Warnings)
			}
		})
	}
}

// What to do about a pack that lost its index is said.
func TestSyncTellsHowToMendAPackWithoutItsIndex(t *testing.T) {
	t.Parallel()

	a := newClone(t, newRemote(t))
	writeTask(t, a, "A")
	syncOK(t, a)
	pack := packFile(t, a, filepath.Join(a, ".git", "objects"), putFiles(t, a, 1)[0])
	ok(t, os.Rename(pack+".idx", pack+".away"))
	res := syncFilesOK(t, a, allWanted)
	if want := "has no index; git index-pack makes it"; len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], filepath.Base(pack)+".pack "+want) {
		t.Errorf("warnings = %q, want one with %q", res.Warnings, want)
	}
}

// A remote with two addresses to push to gets a file twice, and it counts once.
func TestSyncCountsAFileOnceForTwoPushURLs(t *testing.T) {
	t.Parallel()

	for _, refuses := range []bool{false, true} {
		t.Run(fmt.Sprint("refuses ", refuses), func(t *testing.T) {
			t.Parallel()
			remote, second := newRemote(t), newRemote(t)
			a := newClone(t, remote)
			runGit(t, a, "remote", "set-url", "--push", "origin", remote)
			runGit(t, a, "remote", "set-url", "--add", "--push", "origin", second)
			writeTask(t, a, "A")
			putFiles(t, a, 2)
			hook := "#!/bin/sh\ncase $1 in refs/tasker/files/*) exit 1;; esac\n"
			sent, warnings := 2, []string(nil)
			if refuses {
				sent, warnings = 0, []string{"files: origin refused 2 files: [remote rejected] (hook declined)"}
				for _, r := range []string{remote, second} {
					ok(t, os.MkdirAll(filepath.Join(r, "hooks"), 0o755))
					ok(t, os.WriteFile(filepath.Join(r, "hooks", "update"), []byte(hook), 0o755))
				}
			}
			if res := syncFilesOK(t, a, allWanted); res.FilesSent != sent || !slices.Equal(res.Warnings, warnings) {
				t.Errorf("sent %d files, want %d; warnings %q", res.FilesSent, sent, res.Warnings)
			}
		})
	}
}
