package gitbug_test

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestIdentityCreatedFromGitConfig(t *testing.T) {
	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	first, err := r.Identity()
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.Identity()
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Errorf("identity not reused: %q then %q", first, second)
	}
}

func TestIdentityWithoutGitConfigFails(t *testing.T) {
	dir := testrepo.NewBare(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	_, err = r.Identity()
	if !errors.Is(err, gitbug.ErrNoIdentity) {
		t.Fatalf("err = %v, want ErrNoIdentity", err)
	}
	if !strings.Contains(err.Error(), `git config user.email`) {
		t.Errorf("error must point at the fix, got: %v", err)
	}
}

// TestIdentityWithoutGitUserNameFails covers the half-configured repository:
// git-bug needs a name as well as an email, and failing on it inside git-bug
// produces an internal error instead of advice.
func TestIdentityWithoutGitUserNameFails(t *testing.T) {
	dir := testrepo.NewBare(t)

	cmd := exec.Command("git", "config", "user.email", "test@example.com")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git config user.email: %v\n%s", err, out)
	}

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	_, err = r.Identity()
	if !errors.Is(err, gitbug.ErrNoName) {
		t.Fatalf("err = %v, want ErrNoName", err)
	}
	if !strings.Contains(err.Error(), `git config user.name`) {
		t.Errorf("error must point at the fix, got: %v", err)
	}
}

// TestIdentityIgnoresAStaleConfiguredId covers git-bug.identity, which git
// config keeps for git-bug as much as for tasker: it can name an identity the
// board does not have, and a write must not fail with "not found", whether the
// identity is git-bug's (carried onto the board) or found nowhere (replaced).
func TestIdentityIgnoresAStaleConfiguredId(t *testing.T) {
	t.Run("unknown id", func(t *testing.T) {
		dir := testrepo.New(t)
		git(t, dir, "config", "git-bug.identity", strings.Repeat("ab", 32))
		create(t, dir, "On the board")
	})
	t.Run("git-bug's own identity", func(t *testing.T) {
		// git-bug set git-bug.identity to an identity under refs/identities,
		// which is not on the board.
		dir := testrepo.New(t)
		gitbugtest.Ticket(t, dir, "In git-bug", "")
		create(t, dir, "On the board")
	})
}

// configuredIdentity is git config git-bug.identity in dir.
func configuredIdentity(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "config", "git-bug.identity")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git config git-bug.identity: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// TestIdentityCarriesTheConfiguredGitBugIdentity covers a git-bug repository:
// git-bug.identity names git-bug's own identity, which the first write brings
// onto the board, leaving the config as git-bug set it.
func TestIdentityCarriesTheConfiguredGitBugIdentity(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "In git-bug", "")
	want := configuredIdentity(t, dir)
	oldHead := gitbugtest.Head(t, dir, "identities", want)

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	got, err := r.Identity()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("Identity() = %s, want git-bug's %s", got, want)
	}
	if cfg := configuredIdentity(t, dir); cfg != want {
		t.Errorf("git-bug.identity = %s, want it left at %s", cfg, want)
	}
	converted, err := r.ConvertedHeadForTest("identities", want, oldHead)
	if err != nil {
		t.Fatal(err)
	}
	if head, err := r.BoardHeadForTest("identities", want); err != nil || head != converted {
		t.Errorf("board identities/%s = %q, %v; want %s", want, head, err, converted)
	}
}

// TestTaskerNewInAGitBugRepoActsAsTheGitBugUser: a task created in a git-bug
// repository is authored by the identity git-bug acts as.
func TestTaskerNewInAGitBugRepoActsAsTheGitBugUser(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "In git-bug", "")
	want := configuredIdentity(t, dir)

	var out, errOut bytes.Buffer
	if code := cli.Run([]string{"new", "t"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("tasker new: exit %d\n%s", code, errOut.String())
	}

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)
	snaps, _, err := r.Snapshots()
	if err != nil || len(snaps) != 1 {
		t.Fatalf("Snapshots = %d tasks, %v; want the new one", len(snaps), err)
	}
	if author, err := r.AuthorForTest(snaps[0].ID); err != nil || author != want {
		t.Errorf("author = %q, %v; want git-bug's %s", author, err, want)
	}
}

// TestIdentityStillCreatedWhenConfigNamesNothing: an id found neither on the
// board nor under refs/identities is replaced by a new identity.
func TestIdentityStillCreatedWhenConfigNamesNothing(t *testing.T) {
	dir := testrepo.New(t)
	stale := strings.Repeat("ab", 32)
	git(t, dir, "config", "git-bug.identity", stale)

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)

	got, err := r.Identity()
	if err != nil {
		t.Fatal(err)
	}
	if got == stale {
		t.Fatalf("Identity() = the stale id %s", stale)
	}
	if cfg := configuredIdentity(t, dir); cfg != got {
		t.Errorf("git-bug.identity = %s, want the new %s", cfg, got)
	}
}
