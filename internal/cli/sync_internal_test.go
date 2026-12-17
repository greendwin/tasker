package cli

import (
	"errors"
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

	res, err := app.Sync(dir, gitbug.SyncOptions{Stderr: e.stderr})
	if err != nil {
		t.Fatal(err)
	}
	err = e.reportMoved(res, func() (*app.App, error) { return nil, errOpen })
	if !errors.Is(err, errOpen) {
		t.Fatalf("err = %v, want %v", err, errOpen)
	}
	if want := "Sent 1 task to origin: " + id[:7] + ".\n"; out.String() != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestSyncLeavesNoOpenedApp(t *testing.T) {
	dir, _ := syncedClone(t)
	e, _ := testEnv(dir, nil)
	cmd := newSyncCmd(e)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if e.opened != nil {
		t.Errorf("e.opened is still set after sync closed its app")
	}
}
