package gitbug

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/testrepo"
)

var testWho = commitIdentity{Name: "Test User", Email: "test@example.com"}

func newBoardRef(t *testing.T) (*boardRef, string) {
	t.Helper()
	dir := testrepo.New(t)
	gitDir := filepath.Join(dir, ".git")
	repo, err := repository.OpenDefault(gitDir, "git-bug")
	if err != nil {
		t.Fatal(err)
	}
	git := repo.(*repository.ComposedRepo).RepoData.(*repository.GoGitRepo)
	return openBoardRef(git, gitDir, testWho), dir
}

func emptyTree(t *testing.T, b *boardRef) repository.Hash {
	t.Helper()
	h, err := b.git.StoreTree(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestBoardCommitCarriesAuthorAndMessage(t *testing.T) {
	b, dir := newBoardRef(t)
	h, err := b.commit(context.Background(), emptyTree(t, b), "", "tasker: bugs 1a2b3c4")
	if err != nil {
		t.Fatal(err)
	}
	got := runGit(t, dir, "log", "-1", "--format=%an%n%ae%n%cn%n%ce%n%s", h.String())
	want := "Test User\ntest@example.com\nTest User\ntest@example.com\ntasker: bugs 1a2b3c4"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFirstBoardCommitHasNoParent(t *testing.T) {
	b, dir := newBoardRef(t)
	h, err := b.commit(context.Background(), emptyTree(t, b), "", "m")
	if err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, dir, "rev-list", "--parents", "-n1", h.String()); got != h.String() {
		t.Fatalf("got %q, want the hash alone", got)
	}
	runGit(t, dir, "fsck", "--strict")

	h2, err := b.commit(context.Background(), emptyTree(t, b), h, "m2")
	if err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, dir, "rev-list", "--parents", "-n1", h2.String()); got != h2.String()+" "+h.String() {
		t.Fatalf("got %q", got)
	}
}

func TestMoveIsCompareAndSwap(t *testing.T) {
	ctx := context.Background()
	b, _ := newBoardRef(t)
	tree := emptyTree(t, b)

	if c, tr, err := b.tip(ctx); err != nil || c != "" || tr != "" {
		t.Fatalf("absent tip = %q %q %v", c, tr, err)
	}
	c1, err := b.commit(ctx, tree, "", "one")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := b.commit(ctx, tree, c1, "two")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.move(ctx, "", c1); err != nil {
		t.Fatal(err)
	}
	if err := b.move(ctx, "", c2); !errors.Is(err, repository.ErrRefChanged) {
		t.Fatalf("got %v, want ErrRefChanged", err)
	}
	if err := b.move(ctx, c1, c2); err != nil {
		t.Fatal(err)
	}
	c, tr, err := b.tip(ctx)
	if err != nil || c != c2 || tr != tree {
		t.Fatalf("tip = %q %q %v", c, tr, err)
	}
}

func TestBoardMessage(t *testing.T) {
	for _, c := range []struct{ ns, key, want string }{
		{"bugs", "1a2b3c4d5", "tasker: bugs 1a2b3c4"},
		{"bugs", "k", "tasker: bugs k"},
		{"bugs", "1234567", "tasker: bugs 1234567"},
	} {
		if got := boardMessage(c.ns, c.key); got != c.want {
			t.Errorf("boardMessage(%q, %q) = %q, want %q", c.ns, c.key, got, c.want)
		}
	}
}
