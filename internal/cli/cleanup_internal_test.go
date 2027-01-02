package cli

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func attachNote(t *testing.T, a *app.App, id, data string) task.File {
	t.Helper()
	p, err := attachment.Prepare([]byte(data), "note.log", true)
	if err != nil {
		t.Fatal(err)
	}
	fs, err := a.AttachFiles(id, []attachment.Prepared{p})
	if err != nil {
		t.Fatal(err)
	}
	return fs[0]
}

// Undoing the removal of a file that was then deleted as unused brings the
// record back, not the data.
func TestUnusedUndo(t *testing.T) {
	t.Parallel()

	b := newUndoBoard(t)
	id := b.id("Lint")
	f := attachNote(t, b.s.App, id, "data")
	if _, err := b.s.Command(func() (render.Summary, error) {
		_, err := b.s.RemoveFiles(id, []int{f.Number})
		return render.Summary{Verb: "remove"}, err
	}); err != nil {
		t.Fatal(err)
	}
	step := b.s.LastStep()
	e, _ := testEnv(b.dir, nil)
	if err := runCleanup(e, strings.NewReader(""), task.CleanupChoice{Unused: true}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := b.s.Command(func() (render.Summary, error) {
		_, err := b.s.Revert(step, 0)
		return render.Summary{Verb: "undo"}, err
	}); err != nil {
		t.Fatal(err)
	}
	files := b.s.Board().Tasks[id].Files
	if len(files) != 1 || files[0] != f || b.s.FileState(files[0]) != task.FileAway {
		t.Errorf("files = %+v, want the record back and the file away", files)
	}
}

// Serial, as all that replace the signals.
func TestCleanupUnusedInterrupted(t *testing.T) {
	dir, _ := syncedClone(t)
	e, out := testEnv(dir, nil)
	var f task.File
	if err := withApp(e, func(a *app.App) error {
		id := mustCreate(t, a, "Two", "").ID
		f = attachNote(t, a, id, "data")
		_, err := a.RemoveFiles(id, []int{1})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	cmd := newSyncCmd(e)
	cmd.SetArgs([]string{}) // nil takes those of the test binary
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	held := func() bool { return strings.Contains(gitIn(t, dir, "", "for-each-ref"), f.Hash) }
	unused := func() (int, error) {
		err := runCleanup(e, strings.NewReader(""), task.CleanupChoice{Unused: true}, true)
		var st *exitStatusError
		if !errors.As(err, &st) {
			t.Fatalf("error = %v, want a status", err)
		}
		return st.code, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stubSignals(t, ctx, os.Interrupt)
	if code, err := unused(); code != 130 || err.Error() != "tasker: interrupted" || !held() {
		t.Errorf("while the remote is asked: %d, %v, held %v", code, err, held())
	}

	// The signal came when all was deleted: what went is said.
	old, calls := syncSignals, 0
	defer func() { syncSignals = old }()
	syncSignals = func() (context.Context, func() os.Signal, func()) {
		calls++
		n := calls
		return context.Background(), func() os.Signal {
			if n == 1 {
				return nil
			}
			return os.Interrupt
		}, func() {}
	}
	out.Reset()
	code, err := unused()
	if code != 130 || err.Error() != "tasker: interrupted after the files on no task were deleted" || held() || !strings.Contains(out.String(), "Deleted 1 file here, ") {
		t.Errorf("after the deletion: %d, %v, held %v\n%s", code, err, held(), out)
	}
}

// A cleanup whose refs stayed says so, also when its command then fails.
// Serial: it replaces the signals.
func TestCleanupStillHereAndInterrupted(t *testing.T) {
	e, a, id, send := interruptible(t)
	f := attachNote(t, a, id, "data")
	p, err := a.PlanCleanup(task.CleanupChoice{Hashes: []string{f.Hash}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.onOpen = func(a *app.App) {
		a.SetReloadForTest(func(func() error) error {
			send(os.Interrupt)
			return errors.New("tasker: no board today")
		})
	}
	_, err = cleanUp(e, p)
	var st *exitStatusError
	if !errors.As(err, &st) || !strings.Contains(err.Error(), "but still here") || !strings.Contains(err.Error(), "interrupted") {
		t.Errorf("error = %v, want both", err)
	}
}

// What was deleted is said also when ending fails after it.
func TestCleanupUnusedSaysWhatWentThenTheError(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	e, out := testEnv(dir, nil)
	var f task.File
	if err := withApp(e, func(a *app.App) error {
		id := mustCreate(t, a, "One", "").ID
		f = attachNote(t, a, id, "data")
		_, err := a.RemoveFiles(id, []int{1})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.onOpen = func(a *app.App) {
		a.SetCleanupWriteForTest(func() { // so not while it plans
			a.SetCloseForTest(func(next func() error) error { return errors.Join(next(), errors.New("tasker: cannot close")) })
		})
	}
	err := runCleanup(e, strings.NewReader(""), task.CleanupChoice{Unused: true}, true)
	if err == nil || strings.Contains(gitIn(t, dir, "", "for-each-ref"), f.Hash) {
		t.Fatalf("error = %v, want one after the file went", err)
	}
	if !strings.HasSuffix(out.String(), "\nDeleted 1 file here, 0.1 MB\n") {
		t.Errorf("stdout:\n%s", out)
	}
}
