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
	"sync"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// allFiles answers life for every file it is asked about.
func allFiles(life task.FileLife) func([]string) (map[string]task.FileLife, error) {
	return func(hashes []string) (map[string]task.FileLife, error) {
		lives := map[string]task.FileLife{}
		for _, h := range hashes {
			lives[h] = life
		}
		return lives, nil
	}
}

func syncFilesOK(t *testing.T, dir string, lives func([]string) (map[string]task.FileLife, error)) SyncResult {
	t.Helper()
	res, err := Sync(dir, SyncOptions{Stderr: io.Discard, FileLives: lives})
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
	if res := syncFilesOK(t, a, allFiles(task.FileLive)); res.FilesSent != n || countRefs(t, remote) != n {
		t.Errorf("sent %d, the remote has %d, want %d", res.FilesSent, countRefs(t, remote), n)
	}
	if res := syncFilesOK(t, b, allFiles(task.FileLive)); res.FilesReceived != n || countRefs(t, b) != n {
		t.Errorf("received %d, B has %d, want %d", res.FilesReceived, countRefs(t, b), n)
	}
	res := syncFilesOK(t, b, allFiles(task.FileDead))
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
	putFiles(t, a, 1)
	syncFilesOK(t, a, allFiles(task.FileLive))
	for _, then := range []task.FileLife{task.FileLive, task.FileUnknown} {
		asked := 0
		syncFilesOK(t, a, func(hashes []string) (map[string]task.FileLife, error) {
			if asked++; asked == 1 {
				return allFiles(task.FileDead)(hashes)
			}
			return allFiles(then)(hashes)
		})
		if asked < 2 || countRefs(t, remote) != 1 || countRefs(t, a) != 1 {
			t.Errorf("asked %d times; the remote has %d and A %d, want both to keep the file", asked, countRefs(t, remote), countRefs(t, a))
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
	syncFilesOK(t, a, allFiles(task.FileLive))
	other := runGitIn(t, remote, "something else", "hash-object", "-w", "--stdin")
	asked := 0
	res := syncFilesOK(t, a, func(hashes []string) (map[string]task.FileLife, error) {
		if asked++; asked == 2 { // right before the deletion
			runGit(t, remote, "update-ref", ref, other)
		}
		return allFiles(task.FileDead)(hashes)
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
	syncFilesOK(t, a, allFiles(task.FileLive))
	syncOK(t, b)
	writeTask(t, a, "A2")
	pushed := sync.OnceFunc(func() {
		syncOK(t, b)
		writeTask(t, b, "B")
		syncOK(t, b)
	})
	res, err := Sync(a, SyncOptions{Stderr: io.Discard, FileLives: allFiles(task.FileDead), hooks: syncHooks{pushed: pushed}})
	ok(t, err)
	if countRefs(t, remote) != 1 || countRefs(t, a) != 1 || len(res.Warnings) != 0 {
		t.Errorf("the remote has %d and A %d, want both to keep the file; warnings %q", countRefs(t, remote), countRefs(t, a), res.Warnings)
	}
	syncFilesOK(t, a, allFiles(task.FileDead))
	if countRefs(t, remote) != 0 || countRefs(t, a) != 0 {
		t.Error("the next sync left the file")
	}
}

// Another clone deletes a file, dead on the board it has, while this one sends
// the board that names it again.
func TestSyncSendsAgainWhatWasDeletedMeanwhile(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	hashes := putFiles(t, a, 2)
	syncFilesOK(t, a, allFiles(task.FileLive))
	writeTask(t, a, "A2")
	pushed := sync.OnceFunc(func() { runGit(t, remote, "update-ref", "-d", fileRefPrefix+hashes[0]) })
	res, err := Sync(a, SyncOptions{Stderr: io.Discard, FileLives: allFiles(task.FileLive), hooks: syncHooks{pushed: pushed}})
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
	res := syncFilesOK(t, a, allFiles(task.FileLive))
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
			syncFilesOK(t, a, allFiles(task.FileLive))
			syncOK(t, b)
			onRemote := 1
			if tc.only {
				runGit(t, remote, "update-ref", "-d", fileRefPrefix+hash)
				onRemote = 0
			}
			asked, moved := 0, ""
			res := syncFilesOK(t, a, func(hashes []string) (map[string]task.FileLife, error) {
				if asked++; asked == tc.during {
					writeTask(t, b, "B")
					syncOK(t, b)
					moved = refOf(t, remote, boardRefName)
				}
				return allFiles(task.FileDead)(hashes)
			})
			if countRefs(t, remote) != onRemote || countRefs(t, a) != 1 || len(res.Warnings) != 0 {
				t.Errorf("the remote has %d and A %d, want %d and 1; warnings %q", countRefs(t, remote), countRefs(t, a), onRemote, res.Warnings)
			}
			if got := refOf(t, remote, boardRefName); moved == "" || got != moved {
				t.Errorf("the remote's board is at %q, want B's %q", got, moved)
			}
			syncFilesOK(t, a, allFiles(task.FileDead))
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
	res := syncFilesOK(t, a, allFiles(task.FileLive))
	wantSent(t, res, id)
	res = syncFilesOK(t, a, allFiles(task.FileDead))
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
	syncFilesOK(t, a, allFiles(task.FileLive))
	syncOK(t, b)
	id := writeTask(t, b, "B")
	syncOK(t, b)
	loseFile(t, a, hashes[0])

	res := syncFilesOK(t, a, allFiles(task.FileLive))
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
				syncFilesOK(t, a, allFiles(task.FileLive))
				syncOK(t, b)
				id := writeTask(t, b, "B")
				syncOK(t, b)
				file := loseFile(t, a, hashes[0])
				ok(t, os.WriteFile(file, []byte(content), 0o444))
				var sent []string
				if sends {
					sent = []string{writeTask(t, a, "A2")}
				}

				res := syncFilesOK(t, a, allFiles(task.FileLive))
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

// An object that is here and cannot be reached may be the only copy of an
// file: its ref stays, and the board comes all the same.
func TestSyncKeepsAnFileOutOfReach(t *testing.T) {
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

	res := syncFilesOK(t, a, allFiles(task.FileLive))
	wantReceived(t, res, id)
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, file+" is out of reach") }) {
		t.Errorf("warnings = %q, want one that names the file", res.Warnings)
	}
	reach()
	if got := refOf(t, a, fileRefPrefix+file); got != file {
		t.Errorf("the file's ref is at %q, want %q", got, file)
	}
	if res := syncFilesOK(t, a, allFiles(task.FileLive)); res.FilesSent != 1 || len(res.Warnings) != 0 {
		t.Errorf("sent %d files, want 1; warnings %q", res.FilesSent, res.Warnings)
	}
}

// A file git may not open says nothing of what is in it. git goes by the name
// that is there and refuses, so this board cannot come.
func TestSyncKeepsAnFileFileItMayNotRead(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no file is unreadable here")
	}

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	hash := putFiles(t, a, 1)[0]
	syncFilesOK(t, a, allFiles(task.FileLive))
	syncOK(t, b)
	writeTask(t, b, "B")
	syncOK(t, b)
	path := objectFile(a, hash)
	ok(t, os.Chmod(path, 0))
	if _, err := Sync(a, SyncOptions{Stderr: io.Discard, FileLives: allFiles(task.FileLive)}); err == nil {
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
func TestSyncKeepsAnFileInAPackOutOfReach(t *testing.T) {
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

			res := syncFilesOK(t, a, allFiles(task.FileLive))
			wantReceived(t, res, id)
			if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, file+" is out of reach: ") }) {
				t.Errorf("warnings = %q, want one that names the file", res.Warnings)
			}
			reach()
			if got := refOf(t, a, fileRefPrefix+file); got != file {
				t.Fatalf("the file's ref is at %q, want %q", got, file)
			}
			if res := syncFilesOK(t, a, allFiles(task.FileLive)); res.FilesSent != 1 || len(res.Warnings) != 0 {
				t.Errorf("sent %d files, want 1; warnings %q", res.FilesSent, res.Warnings)
			}
		})
	}
}

// A pack without its index has data that git does not see.
func TestSyncKeepsAnFileInAPackWithoutItsIndex(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	file := putFiles(t, a, 1)[0]
	idx := packFile(t, a, filepath.Join(a, ".git", "objects"), file) + ".idx"
	ok(t, os.Rename(idx, idx+".away"))
	syncFilesOK(t, a, allFiles(task.FileLive))
	if got := refOf(t, a, fileRefPrefix+file); got != file {
		t.Errorf("the file's ref is at %q, want %q", got, file)
	}
}

// After a git gc one pack has the board and the files. Whether the board can
// come without it is git's business; the ref of a file never sent stays, and
// an error tells of it.
func TestSyncKeepsAnFileWhenTheOnlyPackIsOutOfReach(t *testing.T) {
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

				res, err := Sync(a, SyncOptions{Stderr: io.Discard, NoPrompt: noPrompt, FileLives: allFiles(task.FileLive)})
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
				if res := syncFilesOK(t, a, allFiles(task.FileLive)); res.FilesSent != 1 {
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

	_, err := Sync(a, SyncOptions{Stderr: io.Discard, FileLives: allFiles(task.FileLive)})
	if err == nil {
		t.Fatal("the sync went past the other broken ref")
	}
	if !strings.HasPrefix(err.Error(), "tasker: git fetch origin: ") ||
		!strings.Contains(err.Error(), "; files: the data of 1 file was missing here") {
		t.Errorf("error = %q, want git's reason and the file", err)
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

	_, err := Sync(a, SyncOptions{Stderr: io.Discard, FileLives: allFiles(task.FileLive)})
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
			syncFilesOK(t, a, allFiles(task.FileLive))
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
			_, err := Sync(a, SyncOptions{Stderr: io.Discard, FileLives: allFiles(task.FileLive)})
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

	res := syncFilesOK(t, a, allFiles(task.FileLive))
	if got := refsUnder(t, a, fileRefPrefix); got != "" || res.FilesReceived != 0 {
		t.Errorf("A has %q and counts %d files, want none", got, res.FilesReceived)
	}
	syncFilesOK(t, a, allFiles(task.FileDead))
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
	if res := syncFilesOK(t, a, allFiles(task.FileLive)); res.FilesReceived != 0 {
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
	res := syncFilesOK(t, a, allFiles(task.FileLive))
	wantSent(t, res, id)
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "files: ") || !strings.Contains(res.Warnings[0], "missing object") {
		t.Errorf("warnings = %q, want one of files", res.Warnings)
	}
}

func TestSyncFileLivesFailureIsAWarning(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	id := writeTask(t, a, "A")
	putFiles(t, a, 1)
	res := syncFilesOK(t, a, func([]string) (map[string]task.FileLife, error) {
		return nil, errors.New("tasker: no\x1b[31m\nboard")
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
			FileLives: func(hashes []string) (map[string]task.FileLife, error) {
				cancel()
				return allFiles(task.FileDead)(hashes)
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
	syncFilesOK(t, a, allFiles(task.FileLive))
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
	_, err := Sync(a, SyncOptions{Stderr: io.Discard, FileLives: allFiles(task.FileLive)})
	var p *PartialSyncError
	if !errors.As(err, &p) || p.Result.FilesSent != 1 || p.Result.Landed {
		t.Fatalf("err = %#v, want a PartialSyncError with one file", err)
	}
}
