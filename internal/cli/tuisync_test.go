package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	xansi "github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
	"github.com/greendwin/tasker/internal/tui"
)

func TestTUISyncLines(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	moved := gitbug.SyncResult{Remote: "origin", Landed: true, Received: []string{"aaaaaaa1", "bbbbbbb2", "ccccccc3"}}
	both := moved
	both.Sent = []string{"ddddddd4"}
	warned := both
	warned.Warnings = []string{"could not remove scratch refs: locked"}
	timeout := errors.New("tasker: cannot reach origin: timed out after 60s")
	failed := func(n int, merged gitbug.SyncResult) error {
		e := &gitbug.MergeFailedError{Remote: "origin", Merged: merged}
		for range n {
			e.Failed = append(e.Failed, gitbug.MergeFailure{ID: "eeeeeee5", Namespace: "bugs", Reason: "bad"})
		}
		return e
	}
	for _, c := range []struct {
		name string
		res  gitbug.SyncResult
		err  error
		want string
		warn bool
	}{
		{"nothing", gitbug.SyncResult{Remote: "origin"}, nil, "up to date with origin", false},
		{"moved", both, nil, "synced with origin: received 3 tasks, sent 1 task", false},
		{"board only", gitbug.SyncResult{Remote: "origin", Landed: true}, nil, "synced with origin: board changes only", false},
		{"files only", gitbug.SyncResult{Remote: "origin", FilesReceived: 1}, nil, "synced with origin: received 1 file", false},
		{"files, then failed", gitbug.SyncResult{}, &gitbug.PartialSyncError{Result: gitbug.SyncResult{Remote: "origin", FilesSent: 1}, Err: timeout},
			"sent 1 file, then: cannot reach origin: timed out after 60s", true},
		{"warning", warned, nil, "synced with origin: received 3 tasks, sent 1 task · could not remove scratch refs: locked", true},
		{"failed", gitbug.SyncResult{}, timeout, "cannot reach origin: timed out after 60s", true},
		{"moved, then failed", gitbug.SyncResult{}, &gitbug.PartialSyncError{Result: moved, Err: timeout},
			"received 3 tasks, then: cannot reach origin: timed out after 60s", true},
		{"merge failed", gitbug.SyncResult{}, failed(2, gitbug.SyncResult{}), "2 tasks could not be merged; run tasker sync to see them", true},
		{"one merge failed", gitbug.SyncResult{}, failed(1, moved),
			"received 3 tasks, then: 1 task could not be merged; run tasker sync to see it", true},
		{"old tickets", gitbug.SyncResult{}, &gitbug.OldTicketsError{Remote: "origin", Missing: 14},
			"origin has old tickets; run tasker sync to see how to import them", true},
		{"old tickets, files mended", gitbug.SyncResult{}, &gitbug.MendedError{Mended: []string{"files: 1 was missing"}, Err: &gitbug.OldTicketsError{Remote: "origin", Missing: 14}},
			"origin has old tickets; run tasker sync to see how to import them · files: 1 was missing", true},
		{"merge failed, files mended", gitbug.SyncResult{}, failed(2, gitbug.SyncResult{Warnings: []string{"files: 1 was missing"}}),
			"2 tasks could not be merged; run tasker sync to see them · files: 1 was missing", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := &env{dir: dir, syncBoard: syncReturns(c.res, c.err)}
			if got, want := newTUISync(e).run(), (tui.SyncResult{Text: c.want, Warn: c.warn}); got != want {
				t.Errorf("run = %+v\nwant  %+v", got, want)
			}
		})
	}
}

func TestTUISyncDoesNotPrompt(t *testing.T) {
	t.Parallel()

	var got gitbug.SyncOptions
	e := &env{dir: testrepo.New(t), syncBoard: func(_ string, o gitbug.SyncOptions) (gitbug.SyncResult, error) {
		got = o
		return gitbug.SyncResult{Remote: "origin"}, nil
	}}
	newTUISync(e).run()
	if !got.NoPrompt || got.Context == nil || got.Stdin != nil || got.Stderr != nil {
		t.Errorf("options = %+v, want no prompt, a context and no streams", got)
	}
}

// Quitting cancels the sync and waits for it, whatever Options.Sync's caller
// does, and says only what the user would miss.
func TestTUIQuitStopsTheSync(t *testing.T) {
	t.Parallel()

	received := gitbug.SyncResult{Remote: "origin", Landed: true, Received: []string{"aaaaaaa1"}}
	warned := received
	warned.Warnings = []string{"old tickets"}
	for _, c := range []struct {
		name        string
		res         gitbug.SyncResult
		err         error
		slow        bool
		out, errOut string
	}{
		{"nothing moved", gitbug.SyncResult{}, gitbug.ErrSyncInterrupted, false, "", ""},
		{"moved", gitbug.SyncResult{}, &gitbug.PartialSyncError{Result: received, Err: gitbug.ErrSyncInterrupted}, false,
			"Synced with origin: received 1 task.\n", ""},
		{"finished after all", received, nil, false, "Synced with origin: received 1 task.\n", ""},
		{"moved, then failed", gitbug.SyncResult{}, &gitbug.PartialSyncError{Result: received, Err: errors.New("tasker: disk full")}, false,
			"", "tasker: received 1 task, then: disk full\n"},
		{"finished with a warning", warned, nil, false, "", "tasker: synced with origin: received 1 task · old tickets\n"},
		{"slow", gitbug.SyncResult{}, gitbug.ErrSyncInterrupted, true, "", "tasker: stopping the sync…\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			var out, errOut bytes.Buffer
			e := &env{terminal: terminals(&out), stopNotice: time.Minute}
			if c.slow {
				e.stopNotice = time.Millisecond
			}
			started, ended := make(chan struct{}), false
			e.syncBoard = func(_ string, o gitbug.SyncOptions) (gitbug.SyncResult, error) {
				close(started)
				<-o.Context.Done()
				if c.slow {
					time.Sleep(100 * time.Millisecond)
				}
				ended = true
				return c.res, c.err
			}
			e.tuiProgram = func(_ tui.Source, o tui.Options, _ io.Reader, _ io.Writer) error {
				o.Started()
				go o.Sync()
				<-started
				return nil
			}
			if code := runAs(e, []string{"tui"}, &out, &errOut, dir); code != 0 {
				t.Errorf("exit %d", code)
			}
			if !ended {
				t.Error("tasker did not wait for the sync")
			}
			if xansi.Strip(out.String()) != c.out || errOut.String() != c.errOut {
				t.Errorf("stdout %q, stderr %q\nwant   %q, %q", &out, &errOut, c.out, c.errOut)
			}
		})
	}
}

// d8: the prefix of what quitting prints is red after an error alone.
func TestTUIQuitPaintsAFailedSync(t *testing.T) {
	clearNoColor(t)
	received := gitbug.SyncResult{Remote: "origin", Landed: true, Received: []string{"aaaaaaa1"}}
	warned := received
	warned.Warnings = []string{"old tickets"}
	for name, c := range map[string]struct {
		res  gitbug.SyncResult
		err  error
		want string
	}{
		"failed": {err: &gitbug.PartialSyncError{Result: received, Err: errors.New("tasker: disk full")},
			want: "\x1b[31mtasker:\x1b[0m received 1 task, then: disk full\n"},
		"warned": {res: warned, want: "tasker: synced with origin: received 1 task · old tickets\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)
			var out, errOut bytes.Buffer
			e := &env{dir: dir, stdout: &out, stderr: &errOut, terminal: terminals(&errOut)}
			s := newTUISync(e)
			ended := make(chan struct{})
			close(ended)
			s.done, s.end = ended, tuiSyncEnd(dir, c.res, c.err)
			s.stop(e)
			if out.Len() != 0 || errOut.String() != c.want {
				t.Errorf("stdout %q, stderr %q, want %q on stderr", &out, &errOut, c.want)
			}
		})
	}
}

// A sync the TUI already showed the result of is not said again.
func TestTUIQuitAfterASync(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	e := &env{dir: testrepo.New(t), stdout: &out, stderr: &out,
		syncBoard: syncReturns(gitbug.SyncResult{Remote: "origin", Landed: true}, nil)}
	s := newTUISync(e)
	s.run()
	s.stop(e)
	if out.Len() != 0 {
		t.Errorf("printed %q", &out)
	}
}

// F5 right before quitting: Bubble Tea may start the command only after the
// program has ended.
func TestTUISyncAfterQuit(t *testing.T) {
	t.Parallel()

	e := &env{dir: t.TempDir(), stdout: io.Discard, stderr: io.Discard}
	e.syncBoard = func(string, gitbug.SyncOptions) (gitbug.SyncResult, error) {
		t.Error("a sync started after stop")
		return gitbug.SyncResult{}, nil
	}
	s := newTUISync(e)
	s.stop(e)
	s.run()
}

func syncNow(t *testing.T, dir string) {
	t.Helper()
	if _, err := app.Sync(dir, gitbug.SyncOptions{Stderr: io.Discard, Context: context.Background()}); err != nil {
		t.Fatalf("Sync(%s): %v", dir, err)
	}
}

// The TUI's sync merges and heals the board under the TUI's own open app, and
// an edit made there meanwhile survives.
func TestTUISyncHealsUnderAnOpenBoard(t *testing.T) {
	t.Parallel()
	remote := t.TempDir()
	gitIn(t, remote, "", "init", "--bare", "--quiet")
	a, b := testrepo.New(t), testrepo.New(t)
	gitIn(t, a, "", "remote", "add", "origin", remote)
	gitIn(t, b, "", "remote", "add", "origin", remote)

	var story, child, loose string
	seedApp(t, a, func(x *app.App) struct{} {
		story = mustCreate(t, x, "Story", "").ID
		child = mustCreate(t, x, "Child", story).ID
		loose = mustCreate(t, x, "Loose", "").ID
		return struct{}{}
	})
	syncNow(t, a)
	syncNow(t, b)
	// A closes the story while B adds open work under it.
	seedApp(t, a, func(x *app.App) struct{} {
		if _, err := x.SetStatuses([]string{story, child}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
		return struct{}{}
	})
	syncNow(t, a)
	fresh := seedApp(t, b, func(x *app.App) string { return mustCreate(t, x, "Fresh", story).ID })

	open, err := app.OpenWatching(b)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := open.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()
	s := newTUISync(&env{dir: b})
	first := make(chan tui.SyncResult, 1)
	go func() { first <- s.run() }()
	title := "Edited during the sync"
	if _, err := open.Edit(loose, &title, nil); err != nil {
		t.Fatalf("Edit during the sync: %v", err)
	}
	if r := <-first; r.Warn {
		t.Fatalf("sync = %q", r.Text)
	}
	select {
	case <-open.Changed():
	case <-time.After(10 * time.Second):
		t.Error("the open board was not told of the sync's changes")
	}
	if r := s.run(); r.Warn { // sends the edit if the first sync did not
		t.Fatalf("second sync = %q", r.Text)
	}
	if err := open.Reload(); err != nil {
		t.Fatal(err)
	}
	syncNow(t, a)
	other := seedApp(t, a, func(x *app.App) *task.Board { return x.Board() })
	for name, board := range map[string]*task.Board{"open": open.Board(), "other": other} {
		if len(board.Repairs) != 0 {
			t.Errorf("%s: repairs left: %+v", name, board.Repairs)
		}
		if board.Tasks[fresh] == nil || board.Tasks[story].Status == task.StatusDone {
			t.Errorf("%s: the story is not reopened over the fresh task", name)
		}
		if got := board.Tasks[loose].Title; got != title {
			t.Errorf("%s: title = %q, want the edit", name, got)
		}
	}
}

func TestTUIUnsynced(t *testing.T) {
	t.Parallel()
	dir, _ := syncedClone(t)
	want := func(when, remote string, n int) {
		t.Helper()
		if r, got := tuiUnsynced(dir); r != remote || got != n {
			t.Errorf("%s: %q, %d; want %q, %d", when, r, got, remote, n)
		}
	}
	want("before the first sync", "origin", 1)
	syncNow(t, dir)
	want("after it", "origin", 0)
	gitIn(t, dir, "", "remote", "remove", "origin")
	want("without a remote", "", 0)
}
