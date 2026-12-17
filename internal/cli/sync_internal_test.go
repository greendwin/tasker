package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

// A change that names no task or category cannot be made through the CLI
// (every command that writes a task or category changes one), so the line is
// tested directly.
func TestMovedLineNothingNamed(t *testing.T) {
	for _, c := range []struct {
		dir  gitbug.SyncDirection
		want string
	}{
		{gitbug.SyncSent, "Sent board changes to origin."},
		{gitbug.SyncReceived, "Received board changes from origin."},
	} {
		if got := movedLine(c.dir, "origin", true, nameChanged(nil, nil)); got != c.want {
			t.Errorf("movedLine = %q, want %q", got, c.want)
		}
	}
}

func TestChangedNamesSummary(t *testing.T) {
	for _, c := range []struct {
		n    changedNames
		want string
	}{
		{changedNames{named: []string{"a"}}, "1 task"},
		{changedNames{named: []string{"a"}, unreadable: 1, categories: 1},
			"2 tasks (1 this tasker cannot read) and 1 category"},
		{changedNames{unreadable: 2}, "2 tasks this tasker cannot read"},
		{changedNames{categories: 2}, "2 categories"},
		{changedNames{named: []string{"a", "b"}, categories: 1}, "2 tasks and 1 category"},
		{changedNames{}, "no tasks"},
	} {
		if got := c.n.summary(); got != c.want {
			t.Errorf("summary(%+v) = %q, want %q", c.n, got, c.want)
		}
	}
}

// syncedClone is a clone with one task, whose origin is a fresh bare remote.
func syncedClone(t *testing.T) (dir, taskID string) {
	t.Helper()
	remote := t.TempDir()
	gitIn(t, remote, "", "init", "--bare", "--quiet")
	dir = testrepo.New(t)
	gitIn(t, dir, "", "remote", "add", "origin", remote)
	id := seedApp(t, dir, func(a *app.App) string { return mustCreate(t, a, "One", "").ID })
	return dir, id
}

func TestSyncMovedLineWhenOpenFails(t *testing.T) {
	dir, id := syncedClone(t)
	e, out := testEnv(dir, nil)
	errOpen := errors.New("tasker: cannot open the board")
	e.appOpen = func(string) (*app.App, error) { return nil, errOpen }

	cmd := newSyncCmd(e)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); !errors.Is(err, errOpen) {
		t.Fatalf("err = %v, want %v", err, errOpen)
	}
	if want := "Sent 1 task to origin: " + id[:7] + ".\n"; out.String() != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestSyncLeavesNoOpenedApp(t *testing.T) {
	dir, _ := syncedClone(t)
	var opened *app.App
	e, _ := testEnv(dir, func(a *app.App) { opened = a })
	cmd := newSyncCmd(e)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if opened == nil {
		t.Fatal("sync never opened the board to name what moved")
	}
	if e.opened != nil {
		t.Errorf("e.opened is still set after sync closed its app")
	}
}

// stubSync makes the sync command's sync return res and err.
func stubSync(t *testing.T, res gitbug.SyncResult, err error) {
	t.Helper()
	old := syncBoard
	syncBoard = func(string, gitbug.SyncOptions) (gitbug.SyncResult, error) { return res, err }
	t.Cleanup(func() { syncBoard = old })
}

func TestSyncPartialPrintsWhatWentOut(t *testing.T) {
	dir, id := syncedClone(t)
	errRecord := errors.New("tasker: could not record what was sent to origin: locked; run tasker sync again")
	stubSync(t, gitbug.SyncResult{}, &gitbug.PartialSyncError{
		Sent: gitbug.SyncResult{Remote: "origin", Direction: gitbug.SyncSent, Changed: []string{id}},
		Err:  errRecord,
	})
	e, out := testEnv(dir, nil)
	code := runEnv(e, []string{"sync"}, nil)
	if got := out.String(); !strings.HasPrefix(got, "Sent 1 task to origin: ") || !strings.Contains(got, "/"+id[:7]+".") {
		t.Errorf("stdout = %q, want the Sent line naming %s", got, id[:7])
	}
	errOut := e.stderr.(*bytes.Buffer).String()
	if code != 1 || errOut != "tasker: could not record what was sent to origin: locked; run tasker sync again\n" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestSyncPrintsWarnings(t *testing.T) {
	dir, _ := syncedClone(t)
	stubSync(t, gitbug.SyncResult{Remote: "origin", Direction: gitbug.SyncUpToDate,
		Warnings: []string{"could not remove scratch refs: locked"}}, nil)
	e, out := testEnv(dir, nil)
	code := runEnv(e, []string{"sync"}, nil)
	errOut := e.stderr.(*bytes.Buffer).String()
	if code != 0 || out.String() != "Up to date with origin.\n" ||
		errOut != "tasker: warning: could not remove scratch refs: locked\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// stubSignals makes the sync command's context ctx and the signal it reports
// sig.
func stubSignals(t *testing.T, ctx context.Context, sig os.Signal) {
	t.Helper()
	old := syncSignals
	syncSignals = func() (context.Context, func() os.Signal, func()) {
		return ctx, func() os.Signal { return sig }, func() {}
	}
	t.Cleanup(func() { syncSignals = old })
}

// A sync stopped by Ctrl+C says so and ends with status 130 (143 for SIGTERM).
func TestSyncInterruptedExitStatus(t *testing.T) {
	for _, c := range []struct {
		sig  os.Signal
		code int
	}{{os.Interrupt, 130}, {syscall.SIGTERM, 143}} {
		dir, _ := syncedClone(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		stubSignals(t, ctx, c.sig)
		e, out := testEnv(dir, nil)
		code := runEnv(e, []string{"sync"}, nil)
		errOut := e.stderr.(*bytes.Buffer).String()
		if code != c.code || out.String() != "" || errOut != "tasker: interrupted\n" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", c.sig, code, out, errOut)
		}
	}
}

// A sync that finished although a signal came says what it did, then that it
// was interrupted.
func TestSyncFinishedDespiteSignal(t *testing.T) {
	dir, _ := syncedClone(t)
	stubSync(t, gitbug.SyncResult{Remote: "origin", Direction: gitbug.SyncUpToDate}, nil)
	stubSignals(t, context.Background(), os.Interrupt)
	e, out := testEnv(dir, nil)
	code := runEnv(e, []string{"sync"}, nil)
	errOut := e.stderr.(*bytes.Buffer).String()
	if code != 130 || out.String() != "Up to date with origin.\n" ||
		errOut != "tasker: interrupted after the sync finished\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// With no signal, the listener's context stays live until stop and reports no
// signal.
func TestListenSignalsWithoutSignal(t *testing.T) {
	ctx, got, stop := listenSignals()
	if ctx.Err() != nil {
		t.Fatal("context done before any signal")
	}
	stop()
	stop() // idempotent
	if got() != nil {
		t.Errorf("got = %v, want nil", got())
	}
	if ctx.Err() == nil {
		t.Error("context still live after stop")
	}
}

// The diverged refusal closes the board it opened for the names.
func TestDivergedErrorLeavesNoOpenedApp(t *testing.T) {
	dir, id := syncedClone(t)
	var opened *app.App
	e, _ := testEnv(dir, func(a *app.App) { opened = a })
	err := e.divergedError(&gitbug.DivergedError{Remote: "origin", HereOnly: []string{id}})
	if err == nil || !strings.Contains(err.Error(), "/"+id[:7]) {
		t.Fatalf("err = %v, want the refusal naming %s", err, id[:7])
	}
	if opened == nil {
		t.Fatal("divergedError never opened the board")
	}
	if e.opened != nil {
		t.Errorf("e.opened is still set after divergedError closed its app")
	}
}

// A failure after a signal is the interrupt: git, killed by the same Ctrl+C,
// can fail before the signal cancels the sync.
func TestSyncFailureAfterSignalIsInterrupt(t *testing.T) {
	dir, _ := syncedClone(t)
	stubSync(t, gitbug.SyncResult{}, errors.New("tasker: git fetch origin: killed by signal"))
	stubSignals(t, context.Background(), os.Interrupt)
	e, _ := testEnv(dir, nil)
	code := runEnv(e, []string{"sync"}, nil)
	if errOut := e.stderr.(*bytes.Buffer).String(); code != 130 || errOut != "tasker: interrupted\n" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// A push that landed before the boards diverged is said before the refusal.
func TestSyncPartialThenDiverged(t *testing.T) {
	dir, id := syncedClone(t)
	stubSync(t, gitbug.SyncResult{}, &gitbug.PartialSyncError{
		Sent: gitbug.SyncResult{Remote: "origin", Direction: gitbug.SyncSent, Changed: []string{id}},
		Err:  &gitbug.DivergedError{Remote: "origin", HereOnly: []string{id}},
	})
	e, out := testEnv(dir, nil)
	code := runEnv(e, []string{"sync"}, nil)
	errOut := e.stderr.(*bytes.Buffer).String()
	if code != 1 || !strings.HasPrefix(out.String(), "Sent 1 task to origin: ") ||
		!strings.Contains(errOut, "have both changed since they last matched") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}
