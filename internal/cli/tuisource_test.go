package cli

import (
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
	"github.com/greendwin/tasker/internal/tui"
)

func TestTUISourceWritesThroughApp(t *testing.T) {
	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := tuiSource{a}
	var _ tui.Source = s

	created, _, err := s.Create("story", "", "", "backend")
	if err != nil {
		t.Fatal(err)
	}
	if created.Cat != "backend" {
		t.Errorf("Cat = %q", created.Cat)
	}
	if s.Board().Tasks[created.ID] == nil {
		t.Fatal("board lacks the new task")
	}
	if _, err := s.SetStatus(created.ID, task.StatusDone, false); err != nil {
		t.Fatal(err)
	}
	if got := s.Board().Tasks[created.ID].Status; got != task.StatusDone {
		t.Errorf("status = %v, want done", got)
	}
}
