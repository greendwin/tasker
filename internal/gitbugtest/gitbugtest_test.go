package gitbugtest_test

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/cache"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/common"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func TestTicketWritesRefsBugs(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "a title", "a message")

	if len(id) != 64 {
		t.Fatalf("id %q is not 64 hex digits", id)
	}
	if gitbugtest.Head(t, dir, "bugs", id) == "" {
		t.Fatalf("refs/bugs/%s is absent", id)
	}
	ident := gitOut(t, dir, "config", "git-bug.identity")
	if gitbugtest.Head(t, dir, "identities", ident) == "" {
		t.Fatalf("git-bug.identity %q names no ref under refs/identities", ident)
	}
	if gitbugtest.Head(t, dir, "bugs", strings.Repeat("0", 64)) != "" {
		t.Fatal("Head of an absent ref is not empty")
	}
}

func TestCommentCloseLabelAddCommits(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "a title", "a message")

	steps := map[string]func(){
		"comment": func() { gitbugtest.Comment(t, dir, id, "note") },
		"close":   func() { gitbugtest.Close(t, dir, id) },
		"label":   func() { gitbugtest.Label(t, dir, id, "x", "y") },
	}
	for _, name := range []string{"comment", "close", "label"} {
		before := gitbugtest.Head(t, dir, "bugs", id)
		steps[name]()
		after := gitbugtest.Head(t, dir, "bugs", id)
		if after == before {
			t.Fatalf("%s did not move the head", name)
		}
		if parent := gitOut(t, dir, "rev-parse", after+"^"); parent != before {
			t.Fatalf("%s: parent of new head is %s, want %s", name, parent, before)
		}
	}
}

// TestCloseAndLabel checks the effect on the ticket, not only that a commit
// landed: git-bug reads the ticket back closed and with the labels.
func TestCloseAndLabel(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "a title", "")
	gitbugtest.Close(t, dir, id)
	gitbugtest.Label(t, dir, id, "x", "y")

	ctx := context.Background()
	gitDir, err := repository.FindGitDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := repository.OpenDefault(gitDir, "git-bug")
	if err != nil {
		t.Fatal(err)
	}
	c, err := cache.NewRepoCacheNoEvents(repo, nil)
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	b, err := c.Bugs().Resolve(ctx, entity.Id(id))
	if err != nil {
		t.Fatal(err)
	}
	snap := b.Snapshot()
	if snap.Status != common.ClosedStatus {
		t.Errorf("status = %v, want closed", snap.Status)
	}
	var labels []string
	for _, l := range snap.Labels {
		labels = append(labels, string(l))
	}
	slices.Sort(labels)
	if !slices.Equal(labels, []string{"x", "y"}) {
		t.Errorf("labels = %v, want [x y]", labels)
	}
}
