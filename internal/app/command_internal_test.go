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
	if !testrepo.BoardStorage() {
		t.Skip("one-commit commands exist on the board storage only")
	}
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
