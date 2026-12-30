package app_test

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// syncPair is a bare remote and two clones of it, a and b.
func syncPair(t *testing.T) (remote, a, b string) {
	t.Helper()
	remote = t.TempDir()
	gitIn(t, remote, "init", "--bare")
	a, b = testrepo.New(t), testrepo.New(t)
	gitIn(t, a, "remote", "add", "origin", remote)
	gitIn(t, b, "remote", "add", "origin", remote)
	return remote, a, b
}

// taskWithFile makes a task with p on it in dir.
func taskWithFile(t *testing.T, dir string, p picture.Prepared) (id, hash string) {
	t.Helper()
	withApp(t, dir, func(x *app.App) {
		id = mustCreate(t, x, "Task", "")
		hash = attach(t, x, id, p)[0].Hash
	})
	return id, hash
}

// closeTask marks a task done in dir.
func closeTask(t *testing.T, dir, id string) {
	t.Helper()
	withApp(t, dir, func(x *app.App) {
		if _, err := x.SetStatuses([]string{id}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
	})
}

// syncMoves syncs dir and checks how many files that moved, without a warning.
func syncMoves(t *testing.T, dir string, sent, received int) {
	t.Helper()
	res := syncApp(t, dir)
	if res.FilesSent != sent || res.FilesReceived != received {
		t.Errorf("%d files sent and %d received, want %d and %d", res.FilesSent, res.FilesReceived, sent, received)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %q, want none", res.Warnings)
	}
}

func wantHeld(t *testing.T, where, dir, hash string, want bool) {
	t.Helper()
	if got := fileHeld(t, dir, hash); got != want {
		t.Errorf("%s holds the file: %v, want %v", where, got, want)
	}
}

// writeHook installs a hook in the bare repository remote.
func writeHook(t *testing.T, remote, name, body string) {
	t.Helper()
	hook := filepath.Join(remote, "hooks", name)
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestSyncCarriesFiles(t *testing.T) {
	t.Parallel()

	_, a, b := syncPair(t)
	p := testPicture(t, "a.png", 1)
	id, _ := taskWithFile(t, a, p)
	syncMoves(t, a, 1, 0)
	syncMoves(t, b, 0, 1)
	withApp(t, b, func(x *app.App) {
		files, missing, err := x.Files(id, nil)
		if err != nil || len(missing) != 0 || len(files) != 1 {
			t.Fatalf("Files = %d files, %v missing, %v", len(files), missing, err)
		}
		if !bytes.Equal(files[0].Data, p.Data) {
			t.Error("B reads other bytes than A attached")
		}
	})
	syncMoves(t, a, 0, 0)
	syncMoves(t, b, 0, 0)
}

// A received ticket must not name a file nobody has sent yet.
func TestSyncSendsFilesBeforeTheBoard(t *testing.T) {
	t.Parallel()

	remote, a, _ := syncPair(t)
	writeHook(t, remote, "pre-receive", "echo push >>pushes\ncat >>pushes\n")
	_, hash := taskWithFile(t, a, testPicture(t, "a.png", 1))
	syncMoves(t, a, 1, 0)
	log, err := os.ReadFile(filepath.Join(remote, "pushes"))
	if err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, push := range strings.Split(string(log), "push\n")[1:] {
		f := strings.Fields(push)
		if len(f) != 3 {
			t.Fatalf("a push of %q, want one ref", push)
		}
		refs = append(refs, f[2])
	}
	if want := []string{fileRef(hash), "refs/tasker/data"}; strings.Join(refs, " ") != strings.Join(want, " ") {
		t.Errorf("pushed %q, want %q", refs, want)
	}
}

func TestSyncFilesOnEqualBoards(t *testing.T) {
	t.Parallel()

	remote, a, b := syncPair(t)
	_, hash := taskWithFile(t, a, testPicture(t, "a.png", 1))
	syncApp(t, a)
	syncApp(t, b)

	gitIn(t, b, "update-ref", "-d", fileRef(hash))
	syncMoves(t, b, 0, 1)
	wantHeld(t, "B", b, hash, true)

	// The other way too: what the remote lost comes from who has it.
	gitIn(t, remote, "update-ref", "-d", fileRef(hash))
	syncMoves(t, b, 1, 0)
	wantHeld(t, "the remote", remote, hash, true)
}

// Serial: it moves the time files age by.
func TestSyncDeletesDeadFiles(t *testing.T) {
	remote, a, b := syncPair(t)
	id, hash := taskWithFile(t, a, testPicture(t, "a.png", 1))
	_, kept := taskWithFile(t, a, testPicture(t, "b.png", 2))
	syncApp(t, a)
	syncApp(t, b)
	closeTask(t, a, id)

	app.SetFileNowForTest(t, time.Now().Add(13*fileDay))
	syncMoves(t, a, 0, 0)
	wantHeld(t, "the remote", remote, hash, true)
	wantHeld(t, "A", a, hash, true)

	app.SetFileNowForTest(t, time.Now().Add(15*fileDay))
	syncMoves(t, a, 0, 0)
	wantHeld(t, "the remote", remote, hash, false)
	wantHeld(t, "A", a, hash, false)
	wantHeld(t, "B before its sync", b, hash, true)

	// B has something to send as well, so it goes through both file steps.
	withApp(t, b, func(x *app.App) { mustCreate(t, x, "Another", "") })
	syncMoves(t, b, 0, 0)
	wantHeld(t, "the remote", remote, hash, false)
	wantHeld(t, "B", b, hash, false)
	for where, dir := range map[string]string{"the remote": remote, "A": a, "B": b} {
		wantHeld(t, where, dir, kept, true)
	}
}

// What was taken off a ticket before it was ever synced never leaves this
// machine, though its data stays here for an undo.
func TestSyncKeepsBackWhatNoTicketNames(t *testing.T) {
	t.Parallel()

	for name, takeOff := range map[string]func(t *testing.T, a *app.App, id string){
		"removed": func(t *testing.T, a *app.App, id string) { removeFiles(t, a, id, 1) },
		"replaced": func(t *testing.T, a *app.App, id string) {
			replaceFile(t, a, id, 1, testPicture(t, "other.png", 2))
		},
		"deleted": func(t *testing.T, a *app.App, id string) {
			if _, err := a.Delete(id, false); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			remote, a, _ := syncPair(t)
			id, hash := taskWithFile(t, a, testPicture(t, "a.png", 1))
			withApp(t, a, func(x *app.App) { takeOff(t, x, id) })
			sent := 0
			if name == "replaced" {
				sent = 1
			}
			syncMoves(t, a, sent, 0)
			wantHeld(t, "the remote", remote, hash, false)
			wantHeld(t, "A", a, hash, true)
			syncMoves(t, a, 0, 0) // on equal boards too
			wantHeld(t, "the remote", remote, hash, false)
			wantHeld(t, "A", a, hash, true)
		})
	}
}

func TestSyncAfterUndoingAnAttach(t *testing.T) {
	t.Parallel()

	remote, a, _ := syncPair(t)
	var hash string
	withApp(t, a, func(x *app.App) {
		id := mustCreate(t, x, "Task", "")
		step := act(t, x, func() error {
			hash = attach(t, x, id, testPicture(t, "a.png", 1))[0].Hash
			return nil
		})
		revert(t, x, step)
	})
	syncMoves(t, a, 0, 0)
	wantHeld(t, "the remote", remote, hash, false)
	wantHeld(t, "A", a, hash, true)
}

func TestSyncAfterUndoingARemoval(t *testing.T) {
	t.Parallel()

	remote, a, _ := syncPair(t)
	id, hash := taskWithFile(t, a, testPicture(t, "a.png", 1))
	withApp(t, a, func(x *app.App) {
		step := act(t, x, func() error { removeFiles(t, x, id, 1); return nil })
		syncMoves(t, a, 0, 0)
		revert(t, x, step)
	})
	syncMoves(t, a, 1, 0)
	wantHeld(t, "the remote", remote, hash, true)
}

// Serial: it moves the time files age by.
func TestSyncSendsTheFilesOfAJustClosedTicket(t *testing.T) {
	remote, a, _ := syncPair(t)
	id, hash := taskWithFile(t, a, testPicture(t, "a.png", 1))
	closeTask(t, a, id)
	app.SetFileNowForTest(t, time.Now().Add(fileDay))
	syncMoves(t, a, 1, 0)
	wantHeld(t, "the remote", remote, hash, true)
}

// A file the remote has already stays there for its two weeks once it is off
// its ticket, and a clone without it still gets it, for an undo. Serial: it
// moves the time files age by.
func TestSyncKeepsASentFileForItsTwoWeeks(t *testing.T) {
	remote, a, b := syncPair(t)
	id, hash := taskWithFile(t, a, testPicture(t, "a.png", 1))
	syncMoves(t, a, 1, 0)
	withApp(t, a, func(x *app.App) { removeFiles(t, x, id, 1) })
	app.SetFileNowForTest(t, time.Now().Add(13*fileDay))
	syncMoves(t, a, 0, 0)
	syncMoves(t, b, 0, 1)
	wantHeld(t, "the remote", remote, hash, true)
	wantHeld(t, "A", a, hash, true)
	app.SetFileNowForTest(t, time.Now().Add(15*fileDay))
	syncMoves(t, a, 0, 0)
	wantHeld(t, "the remote", remote, hash, false)
	wantHeld(t, "A", a, hash, false)
}

// Another clone may be about to send the board that names the file.
func TestSyncLeavesUnknownFiles(t *testing.T) {
	t.Parallel()

	remote, a, _ := syncPair(t)
	taskWithFile(t, a, testPicture(t, "a.png", 1))
	unknown := writeBlob(t, remote, "someone's picture")
	gitIn(t, remote, "update-ref", fileRef(unknown), unknown)
	mine := writeBlob(t, a, "a picture attached meanwhile")
	gitIn(t, a, "update-ref", fileRef(mine), mine)
	syncMoves(t, a, 1, 0)
	syncMoves(t, a, 0, 0)
	wantHeld(t, "the remote", remote, unknown, true)
	wantHeld(t, "A", a, unknown, false)
	wantHeld(t, "A", a, mine, true)
	wantHeld(t, "the remote", remote, mine, false)
}

func TestSyncFileFailureIsAWarning(t *testing.T) {
	t.Parallel()

	remote, a, _ := syncPair(t)
	writeHook(t, remote, "update", "case \"$1\" in refs/tasker/files/*) exit 1;; esac\n")
	id, _ := taskWithFile(t, a, testPicture(t, "a.png", 1))
	res := syncApp(t, a)
	if len(res.Sent) != 1 || res.Sent[0] != id || res.FilesSent != 0 {
		t.Errorf("sent %v and %d files, want the task alone", res.Sent, res.FilesSent)
	}
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "files: ") || !strings.Contains(res.Warnings[0], "hook declined") {
		t.Errorf("warnings = %q, want one of files with git's reason", res.Warnings)
	}
	if got, want := boardTip(t, remote), boardTip(t, a); got != want {
		t.Errorf("remote board %s, want %s", got, want)
	}
}

func TestSyncOldTaskerBoard(t *testing.T) {
	t.Parallel()

	_, a, b := syncPair(t)
	withApp(t, a, func(x *app.App) { mustCreate(t, x, "Task", "") })
	for _, dir := range []string{a, b, b} {
		var stderr bytes.Buffer
		res, err := app.Sync(dir, gitbug.SyncOptions{Stderr: &stderr})
		if err != nil {
			t.Fatal(err)
		}
		if res.FilesSent != 0 || res.FilesReceived != 0 || len(res.Warnings) != 0 || stderr.Len() != 0 {
			t.Errorf("result %+v, stderr %q: want no word of files", res, stderr.String())
		}
	}
}

// Without files a sync asks the remote once and does not read the board for
// them. Serial: it sets the environment.
func TestSyncWithoutFilesCostsOneQuestion(t *testing.T) {
	_, a, _ := syncPair(t)
	withApp(t, a, func(x *app.App) { mustCreate(t, x, "Task", "") })
	syncApp(t, a) // the first one asks the remote for old tickets too
	withApp(t, a, func(x *app.App) { mustCreate(t, x, "Another", "") })
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	_, err := app.Sync(a, gitbug.SyncOptions{Stderr: io.Discard,
		FileLives: func(hashes []string) (map[string]task.FileLife, error) {
			t.Errorf("asked about %q", hashes)
			return nil, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(log), "built-in: git ls-remote"); n != 1 {
		t.Errorf("%d ls-remote, want 1", n)
	}
}

// A ticket can name any file of the repository: that is no reason to send it.
func TestSyncDoesNotSendWhatATicketNames(t *testing.T) {
	t.Parallel()

	remote, a, _ := syncPair(t)
	secret := writeBlob(t, a, "a private file")
	var id string
	withApp(t, a, func(x *app.App) { id = mustCreate(t, x, "Task", "") })
	setRawLabels(t, a, id, []string{strangeFile(1, secret, "x.png").Label()}, nil)
	syncMoves(t, a, 0, 0)
	wantHeld(t, "A", a, secret, false)
	wantHeld(t, "the remote", remote, secret, false)
	cmd := exec.Command("git", "cat-file", "-e", secret)
	cmd.Dir = remote
	if cmd.Run() == nil {
		t.Error("the file reached the remote")
	}
}
