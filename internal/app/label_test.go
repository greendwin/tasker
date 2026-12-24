package app_test

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func boardTip(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "refs/tasker/data")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func TestSetLabelsAddsAndRemoves(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		story := mustCreate(t, a, "Story", "")
		id := mustCreate(t, a, "Task", story)
		before := a.Board().Tasks[id]
		status, parent := before.Status, before.ParentID

		changed, err := a.SetLabels(id, []string{"spec"}, nil)
		if err != nil || !changed {
			t.Fatalf("add spec = %v, %v; want true, nil", changed, err)
		}
		changed, err = a.SetLabels(id, []string{"plan"}, []string{"spec"})
		if err != nil || !changed {
			t.Fatalf("add plan, remove spec = %v, %v; want true, nil", changed, err)
		}
		got := a.Board().Tasks[id]
		if !slices.Equal(got.Labels, []string{"plan"}) {
			t.Errorf("Labels = %v, want [plan]", got.Labels)
		}
		if got.Status != status || got.ParentID != parent {
			t.Errorf("reserved labels changed: status %v->%v parent %q->%q", status, got.Status, parent, got.ParentID)
		}
	})
}

func TestSetLabelsNoChangeWritesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) {
		id = mustCreate(t, a, "Task", "")
		if _, err := a.SetLabels(id, []string{"spec"}, nil); err != nil {
			t.Fatal(err)
		}
	})
	tip := boardTip(t, dir)
	withApp(t, dir, func(a *app.App) {
		changed, err := a.SetLabels(id, []string{"spec"}, []string{"absent"})
		if err != nil || changed {
			t.Fatalf("SetLabels = %v, %v; want false, nil", changed, err)
		}
	})
	if got := boardTip(t, dir); got != tip {
		t.Errorf("board moved: %s -> %s", tip, got)
	}
}

func TestSetLabelsRefusesSameLabelBothWays(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		_, err := a.SetLabels(id, []string{"x"}, []string{"x"})
		if !errors.Is(err, task.ErrBadLabel) {
			t.Fatalf("err = %v, want ErrBadLabel", err)
		}
		if len(a.Board().Tasks[id].Labels) != 0 {
			t.Errorf("Labels = %v, want none", a.Board().Tasks[id].Labels)
		}
	})
}

func TestSetLabelsReadBackFailureReportsTheChange(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		if _, err := a.SetLabels(id, []string{"x"}, nil); err != nil {
			t.Fatal(err)
		}
		a.SetReloadForTest(func(func() error) error { return errDiskFull })

		// Board and repo both hold x, so adding it is a no-op.
		changed, err := a.SetLabels(id, []string{"x"}, nil)
		if !errors.Is(err, app.ErrReadBack) || changed {
			t.Fatalf("add x = %v, %v; want false, ErrReadBack", changed, err)
		}
		changed, err = a.SetLabels(id, []string{"x", "y"}, nil)
		if !errors.Is(err, app.ErrReadBack) || !changed {
			t.Fatalf("add y = %v, %v; want true, ErrReadBack", changed, err)
		}
		changed, err = a.SetLabels(id, nil, []string{"x"})
		if !errors.Is(err, app.ErrReadBack) || !changed {
			t.Fatalf("remove x = %v, %v; want true, ErrReadBack", changed, err)
		}
	})
}

// A label git-bug accepts but tasker would refuse to add (an imported "good
// first issue") can still be removed.
func TestSetLabelsRemovesLabelWithSpace(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetLabels(id, []string{"good first issue", "todo/a b"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	withApp(t, dir, func(a *app.App) {
		if _, err := a.SetLabels(id, nil, []string{"good first issue", "todo/a b"}); err != nil {
			t.Fatalf("remove = %v, want nil", err)
		}
		if got := a.Board().Tasks[id].Labels; len(got) != 0 {
			t.Errorf("Labels = %v, want none", got)
		}
		if _, err := a.SetLabels(id, nil, []string{"t:status:done"}); !errors.Is(err, task.ErrBadLabel) {
			t.Errorf("remove reserved = %v, want ErrBadLabel", err)
		}
		if _, err := a.SetLabels(id, nil, []string{""}); !errors.Is(err, task.ErrBadLabel) {
			t.Errorf("remove empty = %v, want ErrBadLabel", err)
		}
		if _, err := a.SetLabels(id, []string{"a b"}, nil); !errors.Is(err, task.ErrBadLabel) {
			t.Errorf("add with space = %v, want ErrBadLabel", err)
		}
	})
}

func TestCheckLabelsRefusesTodoAll(t *testing.T) {
	t.Parallel()

	a := &app.App{}
	all := task.TodoScope(task.TodoAll)
	err := a.CheckLabels([]string{all}, nil)
	if !errors.Is(err, task.ErrBadLabel) || !strings.Contains(err.Error(), "todo/all") || !strings.Contains(err.Error(), "reserved") {
		t.Errorf("add: err = %v, want ErrBadLabel naming todo/all as reserved", err)
	}
	if err := a.CheckLabels(nil, []string{all}); err != nil {
		t.Errorf("remove: err = %v, want nil", err)
	}
}

// todo/all cannot be added, but one that arrived with an import can be removed.
func TestSetLabelsRemovesAnExistingTodoAll(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	all := task.TodoScope(task.TodoAll)
	ticket := gitbugtest.Ticket(t, dir, "Imported", "")
	gitbugtest.Label(t, dir, ticket, all)
	if _, err := app.Import(dir, gitbug.ImportCopy); err != nil {
		t.Fatalf("Import: %v", err)
	}

	withApp(t, dir, func(a *app.App) {
		if !slices.Contains(a.Board().Tasks[ticket].Labels, all) {
			t.Fatalf("Labels = %v, want %s from the import", a.Board().Tasks[ticket].Labels, all)
		}
		changed, err := a.SetLabels(ticket, nil, []string{all})
		if err != nil || !changed {
			t.Fatalf("remove %s = %v, %v; want true, nil", all, changed, err)
		}
		if got := a.Board().Tasks[ticket].Labels; slices.Contains(got, all) {
			t.Errorf("Labels = %v, still has %s", got, all)
		}
	})
}
