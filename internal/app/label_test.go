package app_test

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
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
