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
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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

// Under load others can hold the lock for longer than the second git-bug waits.
func TestMoveWaitsForASlowWriter(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	b, dir := newBoardRef(t)
	tree := emptyTree(t, b)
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
	lock := filepath.Join(dir, ".git", "refs", "tasker", "data.lock")
	if err := os.WriteFile(lock, []byte(c1.String()+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	released := make(chan error, 1)
	time.AfterFunc(1500*time.Millisecond, func() { released <- os.Remove(lock) })
	if err := b.move(ctx, c1, c2); err != nil {
		t.Errorf("move = %v, want it to wait for the lock", err)
	}
	if err := <-released; err != nil {
		t.Error(err)
	}
}

// Writers that take the lock in turn can keep it from a move for longer than
// lockWaitWindow; each one's lock holds another commit.
func TestMoveWaitsWhileTheLockChangesHands(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	b, dir := newBoardRef(t)
	tree := emptyTree(t, b)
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
	lock := filepath.Join(dir, ".git", "refs", "tasker", "data.lock")
	hold := func(i int) error { return os.WriteFile(lock, fmt.Appendf(nil, "%040x\n", i), 0o666) }
	if err := hold(0); err != nil {
		t.Fatal(err)
	}
	released := make(chan error, 1)
	go func() {
		var err error
		for i, end := 1, time.Now().Add(lockWaitWindow+2*time.Second); err == nil && time.Now().Before(end); i++ {
			time.Sleep(200 * time.Millisecond)
			err = hold(i)
		}
		released <- errors.Join(err, os.Remove(lock))
	}()
	if err := b.move(ctx, c1, c2); err != nil {
		t.Errorf("move = %v, want it to wait while others take the lock in turn", err)
	}
	if err := <-released; err != nil {
		t.Error(err)
	}
}

func TestLockWait(t *testing.T) {
	t.Parallel()

	type look struct {
		from, to time.Duration // since the move began
		held     string        // "-" when there was no lock to read
		stale    bool
	}
	const w, most = lockWaitWindow, lockWaitMost
	for name, looks := range map[string][]look{
		"the same lock all along": {
			{0, 0, "a", false}, {w - 1, w - 1, "a", false}, {w, w, "a", true},
		},
		"an empty lock is a lock": {
			{0, 0, "", false}, {w, w, "", true},
		},
		"another's lock restarts the wait": {
			{0, 0, "a", false}, {w, w, "b", false}, {2*w - 1, 2*w - 1, "b", false}, {2 * w, 2 * w, "b", true},
		},
		"a free moment restarts the wait": {
			{0, 0, "a", false}, {1, 1, "-", false}, {w, w, "a", false}, {2 * w, 2 * w, "a", true},
		},
		"a slow look is no proof that the lock stayed": {
			{0, w, "a", false}, {w, 2 * w, "a", false}, {2 * w, 2 * w, "a", true},
		},
		"it ends for changing locks too": {
			{0, 0, "a", false}, {most - 1, most - 1, "b", false}, {most, most, "c", true},
		},
		"it ends without a lock to read": {
			{0, 0, "-", false}, {most, most, "-", true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			begin := time.Now()
			wait := lockWait{began: begin}
			for i, l := range looks {
				got := wait.stale(begin.Add(l.from), begin.Add(l.to), l.held, l.held != "-")
				if got != l.stale {
					t.Errorf("look %d: stale = %v, want %v", i, got, l.stale)
				}
			}
		})
	}
}

func TestBoardMessage(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

	if got, want := boardMessage("bugs", "0123456789"), "tasker: bugs 0123456\n"; got != want {
		t.Fatalf("boardMessage = %q, want %q", got, want)
	}
}

func TestSanitizeIdentity(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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
// <gitdir>/<cacheNamespace>. Unlike open it watches no changes and counts no
// git-bug tickets: it is for a board on another ref. Like open, it refuses a
// board holding an identity in a newer format.
func openBoard(dir string, ref func(git *repository.GoGitRepo, gitDir, configDir string) *boardRef, cacheNamespace string) (*Repo, error) {
	o, err := openObjects(dir, cacheNamespace)
	if err != nil {
		return nil, err
	}
	return openBoardOn(o, ref(o.objects, o.gitDir, o.dir), func(string) repository.ChangeSource { return nil })
}

func TestBoardStorageOnAnotherRef(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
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
