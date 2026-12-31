package gitbug

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

var quiet = SyncOptions{Stderr: io.Discard}

func TestListRemoteFiles(t *testing.T) {
	t.Parallel()

	list := func(dir string) RemoteFiles {
		t.Helper()
		rf, err := ListRemoteFiles(dir, quiet)
		ok(t, err)
		return rf
	}
	if rf := list(testrepo.New(t)); rf.Remote != "" {
		t.Errorf("no remote: %+v", rf)
	}
	remote := newRemote(t)
	dir := newClone(t, remote)
	runGit(t, dir, "commit", "--allow-empty", "-m", "code")
	runGit(t, dir, "push", "origin", "HEAD:refs/heads/main")
	if rf := list(dir); rf.Remote != "" {
		t.Errorf("a remote with code alone: %+v, want none", rf)
	}

	// One with files and no board is a remote.
	hashes := putFiles(t, dir, 2)
	tree := runGit(t, dir, "write-tree")
	runGit(t, dir, "push", "origin", fileRefPrefix+hashes[0], fileRefPrefix+hashes[1], tree+":"+fileRefPrefix+tree)
	if rf := list(dir); rf.Remote != "origin" || rf.Board != "" || len(rf.Hashes) != 2 || !rf.Hashes[hashes[0]] {
		t.Errorf("files alone: %+v, want both files, and not the tree", rf)
	}

	writeTask(t, dir, "A")
	syncFilesOK(t, dir, usesOf(nil, nil))
	if rf := list(dir); rf.Remote != "origin" || rf.Board != refOf(t, dir, boardRefName) || len(rf.Hashes) != 2 {
		t.Errorf("a board and files: %+v", rf)
	}

	// The one git config names is asked, not origin.
	runGit(t, dir, "remote", "add", "other", newRemote(t))
	runGit(t, dir, "config", "tasker.sync.remote", "other")
	if rf := list(dir); rf.Remote != "" {
		t.Errorf("the empty one configured: %+v, want none", rf)
	}
}

func TestListRemoteFilesFails(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	dir := newClone(t, remote)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ListRemoteFiles(dir, SyncOptions{Stderr: io.Discard, Context: ctx}); !errors.Is(err, ErrSyncInterrupted) {
		t.Errorf("interrupted: %v", err)
	}
	ok(t, os.RemoveAll(remote))
	if rf, err := ListRemoteFiles(dir, quiet); err == nil || !strings.Contains(err.Error(), "origin") {
		t.Errorf("out of reach: %+v, %v; want an error that names it", rf, err)
	}
	runGit(t, dir, "remote", "rename", "origin", "a")
	runGit(t, dir, "remote", "add", "b", remote)
	want := "tasker: choose a remote with git config tasker.sync.remote: a, b"
	if _, err := ListRemoteFiles(dir, quiet); err == nil || err.Error() != want {
		t.Errorf("two remotes: %v, want %q", err, want)
	}
}

// remoteWithFiles is a clone whose board and n files are on its remote, and
// what that holds.
func remoteWithFiles(t *testing.T, n int) (dir, remote string, rf RemoteFiles, hashes []string) {
	t.Helper()
	remote = newRemote(t)
	dir = newClone(t, remote)
	writeTask(t, dir, "A")
	hashes = putFiles(t, dir, n)
	syncFilesOK(t, dir, allWanted)
	rf, err := ListRemoteFiles(dir, quiet)
	ok(t, err)
	return dir, remote, rf, hashes
}

func TestDeleteRemoteFiles(t *testing.T) {
	t.Parallel()

	const n = maxFileRefspecs + 2
	dir, remote, rf, hashes := remoteWithFiles(t, n)
	deleted, moved, err := DeleteRemoteFiles(dir, rf, hashes[1:], quiet)
	ok(t, err)
	if moved || !slices.Equal(deleted, hashes[1:]) || countRefs(t, remote) != 1 || countRefs(t, dir) != n {
		t.Errorf("moved %v, %d deleted, %d there, %d here", moved, len(deleted), countRefs(t, remote), countRefs(t, dir))
	}
	if refOf(t, remote, boardRefName) != rf.Board {
		t.Error("the board there moved")
	}
}

// Whatever moved a board since the listing keeps every file.
func TestDeleteRemoteFilesOnAnotherBoard(t *testing.T) {
	t.Parallel()

	there := func(t *testing.T, dir, remote string) {
		b := newClone(t, remote)
		syncFilesOK(t, b, allWanted)
		writeTask(t, b, "B")
		syncFilesOK(t, b, allWanted)
	}
	here := func(t *testing.T, dir, remote string) { writeTask(t, dir, "B") }
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, dir, remote string)
		during bool // right before the push
		none   bool // no file to delete there: the board is still looked at
		moved  bool
	}{
		{name: "there", change: there, moved: true},
		{name: "there, before the push", change: there, during: true, moved: true},
		{name: "there, nothing to delete", change: there, none: true, moved: true},
		{name: "here", change: here},
		{name: "here, nothing to delete", change: here, none: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir, remote, rf, hashes := remoteWithFiles(t, 2)
			o := quiet
			if tc.during {
				o.hooks.deleting = func() { tc.change(t, dir, remote) }
			} else {
				tc.change(t, dir, remote)
			}
			if tc.none {
				hashes = nil
			}
			deleted, moved, err := DeleteRemoteFiles(dir, rf, hashes, o)
			if moved != tc.moved || errors.Is(err, ErrBoardMoved) == tc.moved || tc.moved && err != nil {
				t.Errorf("moved %v, %v", moved, err)
			}
			if len(deleted) != 0 || countRefs(t, remote) != 2 || countRefs(t, dir) != 2 {
				t.Errorf("deleted %q; %d there, %d here", deleted, countRefs(t, remote), countRefs(t, dir))
			}
		})
	}
}

func TestDeleteRemoteFilesRefused(t *testing.T) {
	t.Parallel()

	dir, remote, rf, hashes := remoteWithFiles(t, 2)
	hook := filepath.Join(remote, "hooks", "pre-receive")
	ok(t, os.MkdirAll(filepath.Dir(hook), 0o755))
	ok(t, os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755))
	deleted, moved, err := DeleteRemoteFiles(dir, rf, hashes, quiet)
	if err == nil || !strings.Contains(err.Error(), "origin refused to delete 2 files") || moved || len(deleted) != 0 || countRefs(t, remote) != 2 {
		t.Errorf("deleted %q, moved %v, %v", deleted, moved, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := DeleteRemoteFiles(dir, rf, hashes, SyncOptions{Stderr: io.Discard, Context: ctx}); !errors.Is(err, ErrSyncInterrupted) {
		t.Errorf("interrupted: %v", err)
	}
	ok(t, os.RemoveAll(remote))
	if _, _, err := DeleteRemoteFiles(dir, rf, hashes, quiet); err == nil || !strings.HasSuffix(err.Error(), "; origin may have deleted some of the files") {
		t.Errorf("out of reach: %v", err)
	}
}

// deletionHook installs a hook in the bare repository remote. body runs once,
// at the first push that deletes a file.
func deletionHook(t *testing.T, remote, name, body string) {
	t.Helper()
	hook := filepath.Join(remote, "hooks", name)
	ok(t, os.MkdirAll(filepath.Dir(hook), 0o755))
	script := "#!/bin/sh\nwhile read old new ref; do\n" +
		"case \"$new$ref\" in 0000000*refs/tasker/files/*) [ -e done ] || { : >done; " + body + "; } || exit 1;; esac\ndone\n"
	ok(t, os.WriteFile(hook, []byte(script), 0o755))
}

// moveDuringPush makes the next push that deletes files on remote find the
// board there at next, after git has compared it.
func moveDuringPush(t *testing.T, remote, next string) {
	t.Helper()
	deletionHook(t, remote, "pre-receive", "git update-ref "+boardRefName+" "+next)
}

// loseRemoteAfterPush makes the remote unreadable once a push has deleted files.
func loseRemoteAfterPush(t *testing.T, remote string) {
	t.Helper()
	deletionHook(t, remote, "post-receive", "mv HEAD HEAD-away")
}

// A board that lands there during the push, or one that cannot be looked at
// after it, is told together with what went.
func TestDeleteRemoteFilesLooksAgainAfterThePush(t *testing.T) {
	t.Parallel()

	t.Run("moved", func(t *testing.T) {
		t.Parallel()

		dir, remote, rf, hashes := remoteWithFiles(t, 2)
		b := newClone(t, remote)
		syncFilesOK(t, b, nil)
		writeTask(t, b, "B")
		runGit(t, b, "push", "origin", boardRefName+":refs/heads/next")
		moveDuringPush(t, remote, refOf(t, b, boardRefName))
		deleted, moved, err := DeleteRemoteFiles(dir, rf, hashes, quiet)
		if err != nil || !moved || !slices.Equal(deleted, hashes) || countRefs(t, remote) != 0 {
			t.Errorf("deleted %q, moved %v, %v; %d there", deleted, moved, err, countRefs(t, remote))
		}
	})
	t.Run("out of reach", func(t *testing.T) {
		t.Parallel()

		dir, remote, rf, hashes := remoteWithFiles(t, 2)
		loseRemoteAfterPush(t, remote)
		deleted, moved, err := DeleteRemoteFiles(dir, rf, hashes, quiet)
		if err == nil || !strings.HasSuffix(err.Error(), "; the board on origin may have changed: run tasker sync first") || moved || !slices.Equal(deleted, hashes) {
			t.Errorf("deleted %q, moved %v, %v", deleted, moved, err)
		}
	})
}

// What an earlier push deleted is told when a later one does not land.
func TestDeleteRemoteFilesStopsBetweenPushes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		push  int // the push that change comes right before
		do    func(t *testing.T, dir, remote string)
		moved bool
		want  string
	}{
		{name: "refused", push: 2, do: func(t *testing.T, _, remote string) { refuseAllPushes(t, remote) }, want: "origin refused to delete 2 files"},
		{name: "the board there moved", push: 2, moved: true, do: func(t *testing.T, _, remote string) {
			b := newClone(t, remote)
			syncFilesOK(t, b, nil)
			writeTask(t, b, "B")
			syncFilesOK(t, b, nil)
		}},
		{name: "the board here moved", push: 1, do: func(t *testing.T, dir, _ string) { writeTask(t, dir, "B") }, want: ErrBoardMoved.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir, remote, rf, hashes := remoteWithFiles(t, maxFileRefspecs+2)
			o, pushes := quiet, 0
			o.hooks.deleting = func() {
				if pushes++; pushes == tc.push {
					tc.do(t, dir, remote)
				}
			}
			deleted, moved, err := DeleteRemoteFiles(dir, rf, hashes, o)
			if !slices.Equal(deleted, hashes[:maxFileRefspecs]) || countRefs(t, remote) != 2 {
				t.Errorf("%d deleted, %d there; want the first %d gone", len(deleted), countRefs(t, remote), maxFileRefspecs)
			}
			if moved != tc.moved || (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("moved %v, %v; want %q", moved, err, tc.want)
			}
		})
	}
}

// Another clone was faster with one of the files.
func TestDeleteRemoteFilesGoneAlready(t *testing.T) {
	t.Parallel()

	dir, remote, rf, hashes := remoteWithFiles(t, 2)
	runGit(t, remote, "update-ref", "-d", fileRefPrefix+hashes[0])
	deleted, moved, err := DeleteRemoteFiles(dir, rf, hashes, quiet)
	if err == nil || err.Error() != "tasker: the files on origin changed meanwhile: run it again" || moved || len(deleted) != 0 || countRefs(t, remote) != 1 {
		t.Errorf("deleted %q, moved %v, %v", deleted, moved, err)
	}
}
