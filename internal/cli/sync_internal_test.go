package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestChangedNamesSummary(t *testing.T) {
	t.Parallel()

	a, b := changedTask{ref: "a"}, changedTask{ref: "b"}
	for _, c := range []struct {
		n    changedNames
		want string
	}{
		{changedNames{named: []changedTask{a}}, "1 task"},
		{changedNames{named: []changedTask{a}, unreadable: 1, categories: 1},
			"2 tasks (1 this tasker cannot read) and 1 category"},
		{changedNames{unreadable: 2}, "2 tasks this tasker cannot read"},
		{changedNames{categories: 2}, "2 categories"},
		{changedNames{named: []changedTask{a, b}, categories: 1}, "2 tasks and 1 category"},
		{changedNames{}, "no tasks"},
	} {
		if got := c.n.summary(); got != c.want {
			t.Errorf("summary(%+v) = %q, want %q", c.n, got, c.want)
		}
	}
}

// summaryBoard is a clone holding 14 tasks titled T01..T14, with a fresh
// bare remote as origin; refs are their alias/ids as the summary prints them,
// in the order it sorts them.
func summaryBoard(t *testing.T) (dir string, ids, refs []string) {
	t.Helper()
	dir, _ = syncedClone(t)
	seedApp(t, dir, func(a *app.App) struct{} {
		for i := 1; i <= 14; i++ {
			tk := mustCreate(t, a, fmt.Sprintf("T%02d", i), "")
			ids = append(ids, tk.ID)
		}
		return struct{}{}
	})
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	byRef := map[string]string{}
	for _, id := range ids {
		ref := render.HeaderRef(a.Board().Tasks[id])
		refs = append(refs, ref)
		byRef[ref] = id
	}
	slices.Sort(refs)
	ids = ids[:0]
	for _, r := range refs {
		ids = append(ids, byRef[r])
	}
	return dir, ids, refs
}

func TestSyncSummaryLines(t *testing.T) {
	t.Parallel()

	dir, ids, refs := summaryBoard(t)
	title := func(i int) string {
		a, err := app.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := a.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
		}()
		return a.Board().Tasks[ids[i]].Title
	}
	item := func(verb string, i int) string {
		return fmt.Sprintf("  %-8s  %s  %s", verb, refs[i], title(i))
	}
	var twelve []string
	for i := range 12 {
		twelve = append(twelve, item("received", i))
	}
	for _, c := range []struct {
		name    string
		res     gitbug.SyncResult
		verbose bool
		want    []string
	}{
		{"up to date", gitbug.SyncResult{Remote: "origin"}, false,
			[]string{"Up to date with origin."}},
		{"board changes only", gitbug.SyncResult{Remote: "origin", Landed: true}, false,
			[]string{"Synced with origin: board changes only."}},
		{"received one", gitbug.SyncResult{Remote: "origin", Received: ids[:1], Landed: true}, false,
			[]string{"Synced with origin: received 1 task.", item("received", 0)}},
		{"all three", gitbug.SyncResult{Remote: "origin", Received: ids[3:6], Merged: ids[1:3],
			Sent: ids[6:11], Landed: true}, false,
			[]string{"Synced with origin: received 3 tasks, merged 2 tasks, sent 5 tasks.",
				item("received", 3), item("received", 4), item("received", 5),
				item("merged", 1), item("merged", 2)}},
		{"twelve received", gitbug.SyncResult{Remote: "origin", Received: ids[:12], Landed: true}, false,
			append([]string{"Synced with origin: received 12 tasks."}, append(slices.Clone(twelve[:10]), "  … and 2 more")...)},
		{"verbose", gitbug.SyncResult{Remote: "origin", Received: ids[:12], Sent: ids[12:], Landed: true}, true,
			append(append([]string{"Synced with origin: received 12 tasks, sent 2 tasks."}, twelve...),
				item("sent", 12), item("sent", 13))},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, out := testEnv(dir, nil)
			e.syncBoard = syncReturns(c.res, nil)
			args := []string{"sync"}
			if c.verbose {
				args = append(args, "-v")
			}
			if code := runEnv(e, args, nil); code != 0 {
				t.Fatalf("exit %d, stderr %q", code, e.stderr)
			}
			if want := strings.Join(c.want, "\n") + "\n"; out.String() != want {
				t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
			}
		})
	}
}

func TestSyncTextFiles(t *testing.T) {
	t.Parallel()

	one := []string{"abcdef0123"}
	for _, c := range []struct {
		res  gitbug.SyncResult
		want string
	}{
		{gitbug.SyncResult{Remote: "origin", Sent: one, Landed: true, FilesSent: 2, FilesReceived: 1},
			"Synced with origin: sent 1 task, sent 2 files, received 1 file."},
		{gitbug.SyncResult{Remote: "origin", FilesSent: 1}, "Synced with origin: sent 1 file."},
		{gitbug.SyncResult{Remote: "origin", FilesReceived: 2}, "Synced with origin: received 2 files."},
		{gitbug.SyncResult{Remote: "origin", Sent: one, Landed: true}, "Synced with origin: sent 1 task."},
		{gitbug.SyncResult{Remote: "origin", Landed: true}, "Synced with origin: board changes only."},
		{gitbug.SyncResult{Remote: "origin"}, "Up to date with origin."},
	} {
		if got := syncLines(c.res, nil, false, false)[0]; got != c.want {
			t.Errorf("%+v: %q, want %q", c.res, got, c.want)
		}
	}
}

func TestSyncMergeFailedMessage(t *testing.T) {
	t.Parallel()

	dir, ids, refs := summaryBoard(t)
	e, out := testEnv(dir, nil)
	e.syncBoard = syncReturns(gitbug.SyncResult{}, &gitbug.MergeFailedError{
		Remote: "origin",
		Failed: []gitbug.MergeFailure{
			{ID: ids[0], Namespace: "bugs", Reason: "remote bug is not readable"},
			{ID: "def5678aaaaaaaaaaaaaaaaaaaaa", Namespace: "bugs", Reason: "bad op"},
			{ID: "1234567bbbbbbbbbbbbbbbbb", Namespace: "identities", Reason: "bad identity"},
			{Namespace: "bugs", Reason: "listing failed"},
		},
		Merged: gitbug.SyncResult{Remote: "origin", Received: ids[1:2], Landed: true},
	})
	code := runEnv(e, []string{"sync"}, nil)
	if want := "Synced with origin: received 1 task.\n  received  " + refs[1] + "  T"; !strings.HasPrefix(out.String(), want) {
		t.Errorf("stdout = %q, want the summary first", out)
	}
	w := max(len(refs[0]), len("identity 1234567"))
	want := "tasker: 2 tasks and 1 identity from origin could not be merged and the merge itself failed, so nothing was sent:\n" +
		fmt.Sprintf("  %-*s  remote bug is not readable\n", w, refs[0]) +
		fmt.Sprintf("  %-*s  bad op\n", w, "def5678") +
		fmt.Sprintf("  %-*s  bad identity\n", w, "identity 1234567") +
		fmt.Sprintf("  %-*s  listing failed\n", w, "(merge)") +
		"What merged is kept here. A task damaged on origin is fixed there, one damaged\n" +
		"here is fixed here: fix or remove it on that side and sync again. A task this\n" +
		"tasker cannot read needs a newer tasker on this side.\n"
	if errOut := e.stderr.(*bytes.Buffer).String(); code != 1 || errOut != want {
		t.Errorf("exit %d, stderr:\n%s\nwant:\n%s", code, errOut, want)
	}
}

func TestSyncMergeFailedOneTask(t *testing.T) {
	t.Parallel()

	err := mergeFailedError(&gitbug.MergeFailedError{Remote: "origin",
		Failed: []gitbug.MergeFailure{{ID: "abcdef0123", Namespace: "bugs", Reason: "bad"}}}, nil)
	if want := "tasker: 1 task from origin could not be merged, so nothing was sent:\n  abcdef0  bad\n"; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("err = %q, want prefix %q", err, want)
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

func TestSyncSummaryWhenOpenFails(t *testing.T) {
	t.Parallel()

	dir, id := syncedClone(t)
	e, out := testEnv(dir, nil)
	errOpen := errors.New("tasker: cannot open the board")
	e.appOpen = func(string) (*app.App, error) { return nil, errOpen }

	cmd := newSyncCmd(e)
	cmd.SetArgs([]string{"-v"})
	if err := cmd.Execute(); !errors.Is(err, errOpen) {
		t.Fatalf("err = %v, want %v", err, errOpen)
	}
	if want := "Synced with origin: sent 1 task.\n  sent      " + id[:7] + "\n"; out.String() != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestSyncLeavesNoOpenedApp(t *testing.T) {
	t.Parallel()

	dir, _ := syncedClone(t)
	var opened *app.App
	e, _ := testEnv(dir, func(a *app.App) { opened = a })
	cmd := newSyncCmd(e)
	cmd.SetArgs([]string{}) // nil takes those of the test binary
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

// syncReturns is an env.syncBoard that only returns res and err.
func syncReturns(res gitbug.SyncResult, err error) func(string, gitbug.SyncOptions) (gitbug.SyncResult, error) {
	return func(string, gitbug.SyncOptions) (gitbug.SyncResult, error) { return res, err }
}

func TestSyncPartialPrintsWhatWentOut(t *testing.T) {
	t.Parallel()

	dir, id := syncedClone(t)
	errRecord := errors.New("tasker: could not record what was sent to origin: locked; run tasker sync again")
	e, out := testEnv(dir, nil)
	e.syncBoard = syncReturns(gitbug.SyncResult{}, &gitbug.PartialSyncError{
		Result: gitbug.SyncResult{Remote: "origin", Sent: []string{id}, Landed: true},
		Err:    errRecord,
	})
	code := runEnv(e, []string{"sync"}, nil)
	if got := out.String(); got != "Synced with origin: sent 1 task.\n" {
		t.Errorf("stdout = %q, want the summary of what was sent", got)
	}
	errOut := e.stderr.(*bytes.Buffer).String()
	if code != 1 || errOut != "tasker: could not record what was sent to origin: locked; run tasker sync again\n" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestSyncPrintsWarnings(t *testing.T) {
	t.Parallel()

	dir, _ := syncedClone(t)
	e, out := testEnv(dir, nil)
	e.syncBoard = syncReturns(gitbug.SyncResult{Remote: "origin",
		Warnings: []string{"could not remove scratch refs: locked"}}, nil)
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
	stubSignals(t, context.Background(), os.Interrupt)
	e, out := testEnv(dir, nil)
	e.syncBoard = syncReturns(gitbug.SyncResult{Remote: "origin"}, nil)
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
	t.Parallel()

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

// A failure after a signal is the interrupt: git, killed by the same Ctrl+C,
// can fail before the signal cancels the sync.
func TestSyncFailureAfterSignalIsInterrupt(t *testing.T) {
	dir, _ := syncedClone(t)
	stubSignals(t, context.Background(), os.Interrupt)
	e, _ := testEnv(dir, nil)
	e.syncBoard = syncReturns(gitbug.SyncResult{}, errors.New("tasker: git fetch origin: killed by signal"))
	code := runEnv(e, []string{"sync"}, nil)
	if errOut := e.stderr.(*bytes.Buffer).String(); code != 130 || errOut != "tasker: interrupted\n" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// Ctrl+C after a merge failure still lists the failed tasks, then says it
// was interrupted.
func TestSyncInterruptedDuringFailedMergeListsTheFailures(t *testing.T) {
	dir, _ := syncedClone(t)
	stubSignals(t, context.Background(), os.Interrupt)
	e, _ := testEnv(dir, nil)
	e.syncBoard = syncReturns(gitbug.SyncResult{}, errors.Join(gitbug.ErrSyncInterrupted, &gitbug.MergeFailedError{
		Remote: "origin",
		Failed: []gitbug.MergeFailure{{ID: "def5678aaaaaaaaaaaaaaaaaaaaa", Namespace: "bugs", Reason: "bad op"}},
	}))
	code := runEnv(e, []string{"sync"}, nil)
	errOut := e.stderr.(*bytes.Buffer).String()
	if code != 130 || !strings.Contains(errOut, "def5678  bad op\n") || !strings.HasSuffix(errOut, "tasker: interrupted\n") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// An interrupt that sync itself reports, with no signal seen, is still the
// interrupt after the failed tasks are listed.
func TestSyncInterruptedErrorWithoutSignalListsTheFailures(t *testing.T) {
	dir, _ := syncedClone(t)
	stubSignals(t, context.Background(), nil)
	e, _ := testEnv(dir, nil)
	e.syncBoard = syncReturns(gitbug.SyncResult{}, errors.Join(gitbug.ErrSyncInterrupted, &gitbug.MergeFailedError{
		Remote: "origin",
		Failed: []gitbug.MergeFailure{{ID: "def5678aaaaaaaaaaaaaaaaaaaaa", Namespace: "bugs", Reason: "bad op"}},
	}))
	code := runEnv(e, []string{"sync"}, nil)
	errOut := e.stderr.(*bytes.Buffer).String()
	if code != 130 || !strings.Contains(errOut, "def5678  bad op\n") || !strings.HasSuffix(errOut, "tasker: interrupted\n") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// Push progress is asked for only where someone can watch it.
func TestSyncProgressOnlyInATerminal(t *testing.T) {
	t.Parallel()

	for _, terminal := range []bool{true, false} {
		dir := testrepo.New(t)
		e, _ := testEnv(dir, nil)
		if terminal {
			e.terminal = terminals(e.stderr)
		}
		var got gitbug.SyncOptions
		e.syncBoard = func(_ string, o gitbug.SyncOptions) (gitbug.SyncResult, error) {
			got = o
			return gitbug.SyncResult{Remote: "origin"}, nil
		}
		if code := runEnv(e, []string{"sync"}, nil); code != 0 {
			t.Fatalf("exit %d", code)
		}
		if got.Progress != terminal {
			t.Errorf("Progress = %v with a terminal %v", got.Progress, terminal)
		}
	}
}
