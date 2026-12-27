package app_test

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// boardSubjects is the subject of every commit of refs/tasker/data, newest
// first.
func boardSubjects(t *testing.T, dir string) []string {
	t.Helper()
	cmd := exec.Command("git", "log", "--format=%s", "refs/tasker/data")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func TestCommandWritesOneCommitForACascade(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var c1, c2 string
	withApp(t, dir, func(a *app.App) {
		story := mustCreate(t, a, "Story", "")
		c1 = mustCreate(t, a, "One", story)
		c2 = mustCreate(t, a, "Two", story)
	})
	before := len(boardSubjects(t, dir))

	withApp(t, dir, func(a *app.App) {
		_, err := a.Command(func() (render.Summary, error) {
			_, err := a.SetStatuses([]string{c1, c2}, task.StatusDone, false)
			return render.Summary{Verb: "done", Named: []*task.Task{a.Board().Tasks[c1], a.Board().Tasks[c2]}}, err
		})
		if err != nil {
			t.Fatalf("Command: %v", err)
		}
		want := "tasker: done " + render.HeaderRef(a.Board().Tasks[c1]) + " " + render.HeaderRef(a.Board().Tasks[c2])
		subjects := boardSubjects(t, dir)
		if len(subjects) != before+1 || subjects[0] != want {
			t.Errorf("subjects = %q (before: %d commits), want one new commit %q", subjects, before, want)
		}
	})
}

func TestCommandHealsInItsOwnCommitFirst(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var child, storyB string
	withApp(t, dir, func(a *app.App) {
		storyA := mustCreate(t, a, "Story A", "")
		storyB = mustCreate(t, a, "Story B", "")
		child = mustCreate(t, a, "Child", storyA)
	})
	setRawLabels(t, dir, child, []string{task.ParentPrefix + storyB}, nil)

	withApp(t, dir, func(a *app.App) {
		_, err := a.Command(func() (render.Summary, error) {
			_, err := a.SetStatuses([]string{child}, task.StatusDone, false)
			return render.Summary{Verb: "done", Named: []*task.Task{a.Board().Tasks[child]}}, err
		})
		if err != nil {
			t.Fatalf("Command: %v", err)
		}
		ref := render.HeaderRef(a.Board().Tasks[child])
		subjects := boardSubjects(t, dir)
		if len(subjects) < 2 || subjects[0] != "tasker: done "+ref || subjects[1] != "tasker: heal" {
			t.Errorf("subjects = %q, want the command's commit on top of a heal", subjects)
		}
	})
}

func TestCommandSeesAHealedBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var child, storyB string
	withApp(t, dir, func(a *app.App) {
		storyA := mustCreate(t, a, "Story A", "")
		storyB = mustCreate(t, a, "Story B", "")
		child = mustCreate(t, a, "Child", storyA)
	})
	setRawLabels(t, dir, child, []string{task.ParentPrefix + storyB}, nil)

	withApp(t, dir, func(a *app.App) {
		if len(a.Board().Repairs) == 0 {
			t.Fatal("test setup: board has no repairs")
		}
		_, err := a.Command(func() (render.Summary, error) {
			if n, m := len(a.Board().Repairs), len(a.Board().Conversions); n != 0 || m != 0 {
				t.Errorf("inside the command: %d repairs, %d conversions, want none", n, m)
			}
			return render.Summary{Verb: "noop"}, nil
		})
		if err != nil {
			t.Fatalf("Command: %v", err)
		}
	})
}

func TestCommandErrorKeepsSeparateCommits(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var c1, c2 string
	withApp(t, dir, func(a *app.App) {
		story := mustCreate(t, a, "Story", "")
		c1 = mustCreate(t, a, "One", story)
		c2 = mustCreate(t, a, "Two", story)
	})
	before := len(boardSubjects(t, dir))

	withApp(t, dir, func(a *app.App) {
		boom := errors.New("boom")
		writes := 0
		a.SetWriteForTest(func(id string, to task.Status, next func() error) error {
			writes++
			if writes == 2 {
				return boom
			}
			return next()
		})
		_, err := a.Command(func() (render.Summary, error) {
			_, err := a.SetStatuses([]string{c1, c2}, task.StatusDone, false)
			return render.Summary{Verb: "done", Named: []*task.Task{a.Board().Tasks[c1], a.Board().Tasks[c2]}}, err
		})
		if !errors.Is(err, boom) {
			t.Fatalf("Command err = %v, want boom", err)
		}
		subjects := boardSubjects(t, dir)
		if len(subjects) != before+1 {
			t.Errorf("subjects = %q, want the first write's commit to stay (%d before)", subjects, before)
		}
		for _, s := range subjects {
			if strings.HasPrefix(s, "tasker: done") {
				t.Errorf("commit %q carries the summary of a failed command", s)
			}
		}
	})
}

func TestCommandInsideCommandFails(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		_, err := a.Command(func() (render.Summary, error) {
			_, inner := a.Command(func() (render.Summary, error) { return render.Summary{}, nil })
			if !errors.Is(inner, app.ErrCommandOpen) {
				t.Errorf("inner Command err = %v, want ErrCommandOpen", inner)
			}
			return render.Summary{Verb: "noop"}, nil
		})
		if err != nil {
			t.Fatalf("outer Command: %v", err)
		}
	})
}

// The scope is the App's own: a scope the panic left open would make the next
// Command fail with ErrCommandOpen.
func TestPanicInsideCommandClosesTheScope(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("the panic did not propagate out of Command")
				}
			}()
			_, _ = a.Command(func() (render.Summary, error) {
				panic("boom")
			})
		}()

		_, err := a.Command(func() (render.Summary, error) {
			mustCreate(t, a, "After", "")
			return render.Summary{Verb: "new"}, nil
		})
		if err != nil {
			t.Fatalf("Command after a panic: %v (scope left open?)", err)
		}
	})
}

func TestCommandWithAnEmptySummaryDoesNotSquash(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) {
		id = mustCreate(t, a, "Task", "")
	})
	before := len(boardSubjects(t, dir))
	withApp(t, dir, func(a *app.App) {
		_, err := a.Command(func() (render.Summary, error) {
			if _, err := a.SetStatuses([]string{id}, task.StatusDone, false); err != nil {
				return render.Summary{}, err
			}
			_, err := a.SetStatuses([]string{id}, task.StatusPending, false)
			return render.Summary{}, err
		})
		if err != nil {
			t.Fatalf("Command: %v", err)
		}
	})
	subjects := boardSubjects(t, dir)
	if got := len(subjects) - before; got != 2 {
		t.Errorf("board commits grew by %d, want 2 (not squashed)", got)
	}
	for _, s := range subjects {
		if strings.TrimSpace(s) == "tasker:" {
			t.Errorf("commit subject %q comes from an empty summary", s)
		}
	}
}

// A repair another process made necessary after the board was loaded goes into
// the heal's commit, not into the command's.
func TestCommandReloadsAStaleBoardBeforeItHeals(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		parent, child := mustCreate(t, a, "Parent", ""), mustCreate(t, a, "Child", "")
		setStatusIn(t, a, task.StatusDone, false, parent)
		setRawLabels(t, dir, child, []string{task.ParentPrefix + parent}, nil)

		_, err := a.Command(func() (render.Summary, error) {
			if got := a.Board().Tasks[child].ParentID; got != parent {
				t.Errorf("inside the command the child's parent is %q, want the other's write", got)
			}
			if n := len(a.Board().Repairs); n != 0 {
				t.Errorf("inside the command: %d repairs, want none", n)
			}
			return render.Summary{Verb: "noop"}, nil
		})
		if err != nil {
			t.Fatalf("Command: %v", err)
		}
		if got := boardSubjects(t, dir)[0]; got != "tasker: heal" {
			t.Errorf("the last commit is %q, want the heal", got)
		}
		wantStatus(t, a.Board(), "the parent", parent, task.StatusInProgress)
	})
}
