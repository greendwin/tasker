package gitbug_test

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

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
// board does not have, and a write must adopt a fresh one instead of failing
// with "not found".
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
