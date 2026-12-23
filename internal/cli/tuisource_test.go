package cli

import (
	"os/exec"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
	"github.com/greendwin/tasker/internal/tui"
)

func TestTUISourceWritesThroughApp(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	s := tuiSource{a}
	var _ tui.Source = s

	cat, err := a.NewCategory("backend")
	if err != nil {
		t.Fatal(err)
	}
	created, _, _, err := s.Create("story", "", "", "backend")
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
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	s := tuiSource{a}
	parent, _, _, err := s.Create("parent", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	child, _, _, err := s.Create("child", parent.ID, "", "")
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

// TestTUIMoveBatchIsOneBoardCommit runs a batch of moves in one Command over
// a real App: the board gets one commit, named after the whole batch.
func TestTUIMoveBatchIsOneBoardCommit(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	s := tuiSource{a}
	story, _, _, err := s.Create("Story", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, _, _, err := s.Create("Parent", story.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	x, _, _, err := s.Create("A", story.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	y, _, _, err := s.Create("B", story.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}

	before := boardLog(t, dir)
	_, err = s.Command(func() (render.Summary, error) {
		for _, t := range []*task.Task{x, y} {
			if _, _, err := s.Move(t.ID, p.ID); err != nil {
				return render.Summary{}, err
			}
		}
		return render.Summary{Verb: "move", Named: []*task.Task{x, y}, Target: "under " + render.HeaderRef(p)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	after := boardLog(t, dir)
	if len(after) != len(before)+1 {
		t.Fatalf("the batch added %d commits, want 1:\n%v", len(after)-len(before), after)
	}
	if want := "tasker: move " + render.HeaderRef(x) + " " + render.HeaderRef(y) + " under " + render.HeaderRef(p); after[0] != want {
		t.Errorf("subject = %q, want %q", after[0], want)
	}
}

// boardLog is the subject of every commit of refs/tasker/data, newest first.
func boardLog(t *testing.T, dir string) []string {
	t.Helper()
	cmd := exec.Command("git", "log", "--format=%s", "refs/tasker/data")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		return strings.Split(s, "\n")
	}
	return nil
}

// v3 reaches the TUI: starting a subtask through the source starts its
// pending story too.
func TestTUISourceStartRaisesPendingAncestors(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	s := tuiSource{a}
	story := mustCreate(t, a, "Story", "")
	child := mustCreate(t, a, "Child", story.ID)

	written, err := s.SetStatuses([]string{child.ID}, task.StatusInProgress, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range written {
		found = found || w.ID == story.ID
	}
	if !found {
		t.Errorf("written = %v, want the story among them", written)
	}
	if got := s.Board().Tasks[story.ID].Status; got != task.StatusInProgress {
		t.Errorf("story = %v, want in-progress", got)
	}
}
