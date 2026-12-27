package app

import (
	"math/rand"
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// A heal inside a command is a write nobody asked for, so the command's
// commits stay separate instead of squashing into one carrying its summary.
//
// This is a white-box test because the repair has to appear after the command
// began, and the App's own cache does not see another handle's writes: the
// stray label is written through a.repo.
func TestHealInsideACommandLeavesItUnsquashed(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("OpenWithRand: %v", err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	create := func(title, parent string) string {
		c, err := a.Create(title, parent, "", "")
		if err != nil {
			t.Fatalf("Create(%q): %v", title, err)
		}
		return c.Task.ID
	}
	storyA, storyB := create("Story A", ""), create("Story B", "")
	child := create("Child", storyA)
	before := countBoardCommits(t, dir)

	_, err = a.Command(func() (render.Summary, error) {
		if err := a.repo.SetLabels(child, []string{task.ParentPrefix + storyB}, nil); err != nil {
			return render.Summary{}, err
		}
		if err := a.Reload(); err != nil {
			return render.Summary{}, err
		}
		if len(a.Board().Repairs) == 0 {
			t.Error("test setup: the stray label made no repair")
		}
		_, err := a.SetStatuses([]string{child}, task.StatusDone, false)
		return render.Summary{Verb: "done", Named: []*task.Task{a.Board().Tasks[child]}}, err
	})
	if err != nil {
		t.Fatalf("Command: %v", err)
	}

	out, err := exec.Command("git", "-C", dir, "log", "--format=%s", "refs/tasker/data").Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	if got := countBoardCommits(t, dir); got < before+3 {
		t.Errorf("%d new commits, want at least 3 (stray label, heal, status)", got-before)
	}
	if strings.Contains(string(out), "tasker: done") {
		t.Errorf("a command that healed was squashed:\n%s", out)
	}
}

// reloaded reports whether a command that does nothing loads a's board again.
func reloaded(t *testing.T, a *App) bool {
	t.Helper()
	before := a.Board()
	if _, err := a.Command(func() (render.Summary, error) { return render.Summary{}, nil }); err != nil {
		t.Fatalf("Command: %v", err)
	}
	return a.Board() != before
}

// A squash moves the tip off the commit the board was loaded at. The next
// command loads the board again only when it does not have what the tip has.
//
// This is a white-box test because a command that writes after its last
// reload has to be made through a.repo.
func TestReloadAfterASquash(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		// during runs last in the command, and after once it is over.
		during, after func(t *testing.T, a, other *App, id string)
		// title is what the task has to be called on a's board in the end.
		title                string
		squashed, wantReload bool
	}{
		{name: "nobody else wrote", title: "Mine", squashed: true},
		{name: "another wrote during the command", title: "Theirs", wantReload: true,
			during: func(t *testing.T, _, other *App, id string) { rename(t, other, id, "Theirs") }},
		{name: "another wrote after the command", title: "Theirs", squashed: true, wantReload: true,
			after: func(t *testing.T, _, other *App, id string) { rename(t, other, id, "Theirs") }},
		{name: "a write of its own after the last reload", title: "Later", squashed: true, wantReload: true,
			during: func(t *testing.T, a, _ *App, id string) { rename(t, a, id, "Later") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			a, other := openForTest(t, dir), openForTest(t, dir)
			c, err := a.Create("Task", "", "", "")
			if err != nil {
				t.Fatal(err)
			}
			id := c.Task.ID
			before := countBoardCommits(t, dir)

			_, err = a.Command(func() (render.Summary, error) {
				title, description := "Mine", "two writes"
				if _, err := a.Edit(id, &title, &description); err != nil {
					return render.Summary{}, err
				}
				if tt.during != nil {
					tt.during(t, a, other, id)
				}
				return render.Summary{Verb: "edit"}, nil
			})
			if err != nil {
				t.Fatalf("Command: %v", err)
			}
			if got := countBoardCommits(t, dir) == before+1; got != tt.squashed {
				t.Fatalf("test setup: squashed = %v, want %v", got, tt.squashed)
			}
			if tt.after != nil {
				tt.after(t, a, other, id)
			}

			if got := reloaded(t, a); got != tt.wantReload {
				t.Errorf("reloaded = %v, want %v", got, tt.wantReload)
			}
			if got := a.Board().Tasks[id].Title; got != tt.title {
				t.Errorf("title = %q, want %q", got, tt.title)
			}
		})
	}
}

// rename writes a title without loading a's board again.
func rename(t *testing.T, a *App, id, title string) {
	t.Helper()
	if err := a.repo.SetTitle(id, title); err != nil {
		t.Fatalf("SetTitle: %v", err)
	}
}

func openForTest(t *testing.T, dir string) *App {
	t.Helper()
	a, err := OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("OpenWithRand: %v", err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return a
}

func countBoardCommits(t *testing.T, dir string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-list", "--count", "refs/tasker/data").Output()
	if err != nil {
		t.Fatalf("git rev-list: %v", err)
	}
	n := 0
	for _, c := range strings.TrimSpace(string(out)) {
		n = n*10 + int(c-'0')
	}
	return n
}
