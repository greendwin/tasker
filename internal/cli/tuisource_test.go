package cli

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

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

	cat, err := a.NewCategory("backend")
	if err != nil {
		t.Fatal(err)
	}
	created, _, err := s.Create("story", "", "", "backend")
	if err != nil {
		t.Fatal(err)
	}
	if created.Cat != cat.ID {
		t.Errorf("Cat = %q, want %q", created.Cat, cat.ID)
	}
	if s.Board().Tasks[created.ID] == nil {
		t.Fatal("board lacks the new task")
	}
	if _, err := s.SetStatuses([]string{created.ID}, task.StatusDone, false); err != nil {
		t.Fatal(err)
	}
	if got := s.Board().Tasks[created.ID].Status; got != task.StatusDone {
		t.Errorf("status = %v, want done", got)
	}
}

// TestTUIClosesAParentMarkedWithItsSubtasks drives the TUI over a real
// repository: a parent marked together with its only open subtask closes
// without a question, and app accepts the batch.
func TestTUIClosesAParentMarkedWithItsSubtasks(t *testing.T) {
	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := tuiSource{a}
	parent, _, err := s.Create("parent", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	child, _, err := s.Create("child", parent.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}

	m := tui.New(s, tui.Options{})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	for _, k := range []tea.KeyPressMsg{space, space, {Code: 'd', Text: "d"}} {
		m.Update(k)
	}

	for _, id := range []string{parent.ID, child.ID} {
		if got := s.Board().Tasks[id].Status; got != task.StatusDone {
			t.Errorf("%s status = %v, want done", s.Board().Tasks[id].Title, got)
		}
	}
	if v := m.View().Content; strings.Contains(v, "force") {
		t.Errorf("view shows a refusal:\n%s", v)
	}
}
