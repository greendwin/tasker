package gitbug

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	return openBoardRef(git, gitDir, dir), dir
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
	h, err := b.commit(context.Background(), emptyTree(t, b), "", "tasker: bugs 1a2b3c4", testWho)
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
	h, err := b.commit(context.Background(), emptyTree(t, b), "", "m", testWho)
	if err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, dir, "rev-list", "--parents", "-n1", h.String()); got != h.String() {
		t.Fatalf("got %q, want the hash alone", got)
	}
	runGit(t, dir, "fsck", "--strict")

	h2, err := b.commit(context.Background(), emptyTree(t, b), h, "m2", testWho)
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
	c1, err := b.commit(ctx, tree, "", "one", testWho)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := b.commit(ctx, tree, c1, "two", testWho)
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
		{"bugs", "1a2b3c4d5", "tasker: bugs 1a2b3c4\n"},
		{"bugs", "k", "tasker: bugs k\n"},
		{"bugs", "1234567", "tasker: bugs 1234567\n"},
	} {
		if got := boardMessage(c.ns, c.key); got != c.want {
			t.Errorf("boardMessage(%q, %q) = %q, want %q", c.ns, c.key, got, c.want)
		}
	}
}

func TestBoardMessageEndsInNewline(t *testing.T) {
	if got, want := boardMessage("bugs", "0123456789"), "tasker: bugs 0123456\n"; got != want {
		t.Fatalf("boardMessage = %q, want %q", got, want)
	}
}

func TestSanitizeIdentity(t *testing.T) {
	for _, c := range []struct{ in, want commitIdentity }{
		{commitIdentity{"Ada Lovelace", "ada@x.org"}, commitIdentity{"Ada Lovelace", "ada@x.org"}},
		{commitIdentity{"  Ada  Lovelace ", "ada@x.org"}, commitIdentity{"Ada  Lovelace", "ada@x.org"}},
		{commitIdentity{"Ev<il> \nUser", "<e@x>"}, commitIdentity{"Evil User", "e@x"}},
		{commitIdentity{"", ""}, commitIdentity{"tasker", "tasker@localhost"}},
		{commitIdentity{"<>", "\r\n"}, commitIdentity{"tasker", "tasker@localhost"}},
	} {
		if got := sanitizeIdentity(c.in); got != c.want {
			t.Errorf("sanitizeIdentity(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestHostileIdentityPassesFsck(t *testing.T) {
	b, dir := newBoardRef(t)
	who := sanitizeIdentity(commitIdentity{"Ev<il>\nUser", "a>b@x\r"})
	ctx := context.Background()
	h, err := b.commit(ctx, emptyTree(t, b), "", boardMessage("bugs", "abc"), who)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.move(ctx, "", h); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "fsck", "--strict")
	cmd := exec.Command("git", "cat-file", "-p", "refs/tasker/data")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(out), "\n") {
		t.Errorf("the board commit does not end in a newline:\n%q", out)
	}
}

// openBoard opens the board whose ref ref returns, with its local storage in
// <gitdir>/<cacheNamespace>. Unlike open it does not read tasker.storage or
// look for old refs, and it watches no changes: it is for a board on another
// ref, or for reading the board beside git-bug's refs whatever tasker.storage
// says. Like open, it refuses a board holding an identity in a newer format.
func openBoard(dir string, ref func(git *repository.GoGitRepo, gitDir, configDir string) *boardRef, cacheNamespace string) (*Repo, error) {
	dir, err := absDir(dir)
	if err != nil {
		return nil, err
	}
	gitDir, err := repository.FindGitDir(dir)
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return nil, err
	}
	if err := checkRepoFormat(cfg); err != nil {
		return nil, err
	}
	repo, err := repository.OpenDefault(gitDir, cacheNamespace)
	if err != nil {
		return nil, fmt.Errorf("tasker: opening %s: %w", gitDir, err)
	}
	composed, ok := repo.(*repository.ComposedRepo)
	if !ok {
		_ = repo.Close()
		return nil, fmt.Errorf("tasker: opening %s: unexpected repository type %T", gitDir, repo)
	}
	objects, err := boardObjects(repo, composed, gitDir)
	if err != nil {
		return nil, err
	}
	return openBoardOn(repo, composed, objects, ref(objects, gitDir, dir), gitDir, func(string) repository.ChangeSource { return nil })
}

func TestBoardStorageOnAnotherRef(t *testing.T) {
	dir := testrepo.New(t)
	runGit(t, dir, "config", "tasker.storage", "board")
	createTask(t, dir, "A")
	runGit(t, dir, "update-ref", "refs/tasker/upgrade", "refs/tasker/data")
	runGit(t, dir, "update-ref", "-d", "refs/tasker/data")

	at := func(ns, key string) func(*repository.GoGitRepo, string, string) *boardRef {
		return func(git *repository.GoGitRepo, gitDir, configDir string) *boardRef {
			return openBoardRefAt(git, gitDir, configDir, ns, key)
		}
	}
	r, err := openBoard(dir, at("tasker", "upgrade"), "tasker-upgrade")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	snaps, _, err := r.Snapshots()
	if err != nil || len(snaps) != 1 {
		t.Fatalf("Snapshots() = %d tasks, %v; want 1", len(snaps), err)
	}
	if out, err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "-q", "refs/tasker/data").CombinedOutput(); err == nil {
		t.Errorf("refs/tasker/data exists again: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "tasker-upgrade")); err != nil {
		t.Errorf("the cache namespace was not made: %v", err)
	}
}
