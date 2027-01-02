package gitbug

import (
	"context"
	"errors"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

// The count only feeds a hint: when git-bug's refs cannot be listed, Open
// still succeeds and has nothing to hint at.
func TestOpenWithAnUnlistableRefsBugsHasNoHint(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "In git-bug", "")
	prev := listUnimportedTickets
	t.Cleanup(func() { listUnimportedTickets = prev })
	listUnimportedTickets = func(context.Context, *repository.GoGitRepo, string) (int, error) {
		return 0, errors.New("cannot list")
	}

	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = r.Close() }()
	if n := r.UnimportedTickets(); n != 0 {
		t.Errorf("UnimportedTickets = %d, want 0", n)
	}
}
