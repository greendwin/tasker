package app

import (
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/testrepo"
	"math/rand"
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// n3: the heal commit body lists the repairs that were written. A task whose
// repairs change nothing it stores, so their task stays out of the body.
func TestHealBodyListsOnlyWrittenRepairs(t *testing.T) {
	cancelled := &task.Task{Alias: "a1", ID: "a1000000000", Title: "Cancelled"}
	real := &task.Task{Alias: "b2", ID: "b2000000000", Title: "Real"}
	board := &task.Board{Tasks: map[string]*task.Task{cancelled.ID: cancelled, real.ID: real}}
	// The cancelled task holds x: one repair adds it, another removes it, so
	// it ends held and SetLabels writes nothing.
	snaps := []task.Snapshot{
		{ID: cancelled.ID, Labels: []string{"x"}},
		{ID: real.ID},
	}
	repairs := []task.Repair{
		{TaskID: cancelled.ID, Remove: []string{"x"}},
		{TaskID: cancelled.ID, Add: []string{"x"}},
		{TaskID: real.ID, Add: []string{"y"}},
	}

	net := netRepairs(repairs, snaps)
	if len(net) != 1 || net[0].TaskID != real.ID {
		t.Fatalf("netRepairs = %+v, want only the repair of %s", net, real.ID)
	}
	body := healMessage(board, net)
	if !strings.Contains(body, "Real") || strings.Contains(body, "Cancelled") {
		t.Errorf("heal message = %q, want it to name only the written task", body)
	}
}

// The same, end to end on the board storage: the heal commit's body names the
// task that was written and not the one whose repairs cancelled out.
func TestHealCommitBodyNamesOnlyWrittenTasks(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("heal commit bodies exist on the board storage only")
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
	create := func(title string) string {
		c, err := a.Create(title, "", "", "")
		if err != nil {
			t.Fatalf("Create(%q): %v", title, err)
		}
		return c.Task.ID
	}
	cancelled, written := create("Cancelled"), create("Written")
	snaps, _, err := a.repo.Snapshots()
	if err != nil {
		t.Fatalf("Snapshots: %v", err)
	}
	var held string
	for _, s := range snaps {
		if s.ID == cancelled {
			held = s.Labels[0]
		}
	}
	a.board.Repairs = []task.Repair{
		{TaskID: cancelled, Remove: []string{held}},
		{TaskID: cancelled, Add: []string{held}},
		{TaskID: written, Add: []string{"stray"}},
	}

	if _, err := a.Command(func() (render.Summary, error) { return render.Summary{}, nil }); err != nil {
		t.Fatalf("Command: %v", err)
	}

	out, err := exec.Command("git", "-C", dir, "log", "--format=%x00%s%n%b", "refs/tasker/data").Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	var body string
	for _, c := range strings.Split(string(out), "\x00") {
		if strings.HasPrefix(c, "tasker: heal\n") {
			body = c
			break
		}
	}
	if body == "" {
		t.Fatalf("no heal commit in:\n%s", out)
	}
	if !strings.Contains(body, "Written") || strings.Contains(body, "Cancelled") {
		t.Errorf("heal commit = %q, want it to name Written only", body)
	}
}
