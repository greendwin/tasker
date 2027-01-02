// Package gitbugtest writes git-bug tickets into a repository's refs/bugs and
// refs/identities for tests, through git-bug's own cache over its own
// namespace, as the git-bug CLI would. It imports only git-bug, so it ships in
// no binary.
//
// Every function takes dir, any directory inside the repository, and fails the
// test on error.
package gitbugtest

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/cache"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// namespace is where git-bug keeps its on-disk index inside the git directory.
const namespace = "git-bug"

// Ticket creates an open ticket and returns its id. The first call in a
// repository creates a git-bug identity from user.name and user.email and sets
// git-bug.identity to it, as "git bug user new" would.
func Ticket(t testing.TB, dir, title, message string) string {
	t.Helper()
	ctx := context.Background()
	c := openCache(t, dir)
	defer closeCache(t, c)

	if _, err := c.GetUserIdentity(ctx); errors.Is(err, identity.ErrNoIdentitySet) {
		id, err := c.Identities().NewFromGitUser(ctx)
		if err != nil {
			t.Fatalf("creating the git-bug identity: %v", err)
		}
		if err := c.SetUserIdentity(ctx, id); err != nil {
			t.Fatalf("setting the git-bug identity: %v", err)
		}
	} else if err != nil {
		t.Fatalf("reading the git-bug identity: %v", err)
	}

	b, _, err := c.Bugs().New(ctx, title, message)
	if err != nil {
		t.Fatalf("creating ticket %q: %v", title, err)
	}
	if err := b.Commit(ctx); err != nil {
		t.Fatalf("committing ticket %q: %v", title, err)
	}
	return b.Id().String()
}

// Comment adds a comment to ticket id.
func Comment(t testing.TB, dir, id, text string) {
	t.Helper()
	edit(t, dir, id, func(ctx context.Context, b *cache.BugCache) error {
		_, _, err := b.AddComment(ctx, text)
		return err
	})
}

// Close closes ticket id.
func Close(t testing.TB, dir, id string) {
	t.Helper()
	edit(t, dir, id, func(ctx context.Context, b *cache.BugCache) error {
		_, err := b.Close(ctx)
		return err
	})
}

// Label adds labels to ticket id.
func Label(t testing.TB, dir, id string, labels ...string) {
	t.Helper()
	edit(t, dir, id, func(ctx context.Context, b *cache.BugCache) error {
		_, _, err := b.ChangeLabels(ctx, labels, nil)
		return err
	})
}

// Head returns the commit of refs/<ns>/<id>, or "" when the ref is absent.
func Head(t testing.TB, dir, ns, id string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "--verify", "--quiet", "refs/"+ns+"/"+id)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return ""
		}
		t.Fatalf("resolving refs/%s/%s: %v", ns, id, err)
	}
	return strings.TrimSpace(string(out))
}

// edit resolves ticket id, applies change and commits the result.
func edit(t testing.TB, dir, id string, change func(context.Context, *cache.BugCache) error) {
	t.Helper()
	ctx := context.Background()
	c := openCache(t, dir)
	defer closeCache(t, c)

	b, err := c.Bugs().Resolve(ctx, entity.Id(id))
	if err != nil {
		t.Fatalf("resolving ticket %s: %v", id, err)
	}
	if err := change(ctx, b); err != nil {
		t.Fatalf("changing ticket %s: %v", id, err)
	}
	if err := b.Commit(ctx); err != nil {
		t.Fatalf("committing ticket %s: %v", id, err)
	}
}

func openCache(t testing.TB, dir string) *cache.RepoCache {
	t.Helper()
	gitDir, err := repository.FindGitDir(dir)
	if err != nil {
		t.Fatalf("finding the git directory of %s: %v", dir, err)
	}
	repo, err := repository.OpenDefault(gitDir, namespace)
	if err != nil {
		t.Fatalf("opening %s: %v", gitDir, err)
	}
	c, err := cache.NewRepoCacheNoEvents(repo, nil)
	if err != nil {
		_ = repo.Close()
		t.Fatalf("loading the git-bug cache of %s: %v", gitDir, err)
	}
	return c
}

func closeCache(t testing.TB, c *cache.RepoCache) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Fatalf("closing the git-bug cache: %v", err)
	}
}
