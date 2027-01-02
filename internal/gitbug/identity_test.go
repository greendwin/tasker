package gitbug_test

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	gbidentity "github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestIdentityCreatedFromGitConfig(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
// board does not have, and a write must not fail with "not found".
func TestIdentityIgnoresAStaleConfiguredId(t *testing.T) {
	t.Parallel()

	t.Run("unknown id", func(t *testing.T) {
		dir := testrepo.New(t)
		git(t, dir, "config", "git-bug.identity", strings.Repeat("ab", 32))
		create(t, dir, "On the board")
	})
}

// configValues is every value of key in dir's git config, as git config
// --get-all lists them; none when the key is unset.
func configValues(t *testing.T, dir, key string) []string {
	t.Helper()
	cmd := exec.Command("git", "config", "--get-all", key)
	cmd.Dir = dir
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	if err != nil {
		t.Fatalf("git config --get-all %s: %v", key, err)
	}
	return strings.Fields(string(out))
}

// configuredIdentity is the one value of git config key in dir.
func configuredIdentity(t *testing.T, dir, key string) string {
	t.Helper()
	values := configValues(t, dir, key)
	if len(values) != 1 {
		t.Fatalf("git config %s = %q, want one value", key, values)
	}
	return values[0]
}

// wantConfig checks every value of git config key in dir.
func wantConfig(t *testing.T, dir, key string, want ...string) {
	t.Helper()
	if got := configValues(t, dir, key); !slices.Equal(got, want) {
		t.Errorf("git config %s = %q, want %q", key, got, want)
	}
}

// TestIdentityCarriesTheConfiguredGitBugIdentity covers a git-bug repository:
// git-bug.identity names git-bug's own identity, which the first write brings
// onto the board and names in tasker.identity, leaving git-bug.identity as
// git-bug set it.
func TestIdentityCarriesTheConfiguredGitBugIdentity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "In git-bug", "")
	want := configuredIdentity(t, dir, "git-bug.identity")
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
	wantConfig(t, dir, "tasker.identity", want)
	wantConfig(t, dir, "git-bug.identity", want)
	converted, err := r.ConvertedHeadForTest("identities", want, oldHead)
	if err != nil {
		t.Fatal(err)
	}
	if head, err := r.BoardHeadForTest("identities", want); err != nil || head != converted {
		t.Errorf("board identities/%s = %q, %v; want %s", want, head, err, converted)
	}
}

// TestIdentityKeepsGitBugIdentityAfterACopy covers the common copy flow:
// git-bug's identity is on the board after upgrade --copy and still under
// refs/identities, so a write names it in tasker.identity and leaves
// git-bug.identity set for git-bug to go on using.
func TestIdentityKeepsGitBugIdentityAfterACopy(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "In git-bug", "")
	want := configuredIdentity(t, dir, "git-bug.identity")
	if _, err := gitbug.Import(dir, gitbug.ImportCopy); err != nil {
		t.Fatal(err)
	}

	id := create(t, dir, "After the copy")

	wantConfig(t, dir, "tasker.identity", want)
	wantConfig(t, dir, "git-bug.identity", want)
	if gitbugtest.Head(t, dir, "identities", want) == "" {
		t.Errorf("refs/identities/%s gone after a copy", want)
	}
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)
	if author, err := r.AuthorForTest(id); err != nil || author != want {
		t.Errorf("author = %q, %v; want git-bug's %s", author, err, want)
	}
}

// boardIdentity is the identity a first write in a fresh dir creates on the
// board, with tasker.identity unset again.
func boardIdentity(t *testing.T, dir string) string {
	t.Helper()
	create(t, dir, "First")
	id := configuredIdentity(t, dir, "tasker.identity")
	git(t, dir, "config", "--unset-all", "tasker.identity")
	return id
}

// identityOf opens dir and returns Identity().
func identityOf(t *testing.T, dir string) string {
	t.Helper()
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)
	id, err := r.Identity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// identityCount is how many identities the board holds.
func identityCount(t *testing.T, dir string) int {
	t.Helper()
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)
	return r.IdentityCountForTest()
}

// TestIdentityUsesTaskerIdentity: tasker.identity naming a board identity is
// used as it is, and no config is written.
func TestIdentityUsesTaskerIdentity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	want := boardIdentity(t, dir)
	git(t, dir, "config", "tasker.identity", want)

	if got := identityOf(t, dir); got != want {
		t.Errorf("Identity() = %s, want tasker.identity's %s", got, want)
	}
	if n := identityCount(t, dir); n != 1 {
		t.Errorf("board holds %d identities, want the one", n)
	}
	wantConfig(t, dir, "tasker.identity", want)
	wantConfig(t, dir, "git-bug.identity")
}

// TestIdentityMovesABoardOnlyGitBugIdentity covers a repository tasker 0.5
// wrote to: git-bug.identity names an identity found only on the board. It
// moves to tasker.identity, and git-bug.identity, which breaks git-bug, is
// unset.
func TestIdentityMovesABoardOnlyGitBugIdentity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	want := boardIdentity(t, dir)
	git(t, dir, "config", "git-bug.identity", want)

	if got := identityOf(t, dir); got != want {
		t.Errorf("Identity() = %s, want the board's %s", got, want)
	}
	wantConfig(t, dir, "tasker.identity", want)
	wantConfig(t, dir, "git-bug.identity")
	wantGitBugNoIdentitySet(t, dir)

	id := create(t, dir, "Next")
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo(t, r)
	if author, err := r.AuthorForTest(id); err != nil || author != want {
		t.Errorf("author = %q, %v; want %s", author, err, want)
	}
}

// wantGitBugNoIdentitySet checks that git-bug's own user lookup, over its own
// namespace as the git bug CLI opens it, reports no identity set rather than a
// configured identity it cannot find.
func wantGitBugNoIdentitySet(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "--absolute-git-dir")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse --absolute-git-dir: %v", err)
	}
	repo, err := repository.OpenDefault(strings.TrimSpace(string(out)), "git-bug")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	if _, err := gbidentity.GetUserIdentity(context.Background(), repo); !errors.Is(err, gbidentity.ErrNoIdentitySet) {
		t.Errorf("git-bug's user lookup: %v, want %v", err, gbidentity.ErrNoIdentitySet)
	}
}

// TestIdentityCreatedSetsOnlyTaskerIdentity: with nothing configured, the new
// identity is named in tasker.identity, never in git-bug.identity.
func TestIdentityCreatedSetsOnlyTaskerIdentity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	got := identityOf(t, dir)
	wantConfig(t, dir, "tasker.identity", got)
	wantConfig(t, dir, "git-bug.identity")
}

// TestIdentityIgnoresATaskerIdentityTheBoardLacks: a tasker.identity naming no
// board identity (the board deleted, the config copied) is as if unset.
func TestIdentityIgnoresATaskerIdentityTheBoardLacks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	stale := strings.Repeat("cd", 32)
	git(t, dir, "config", "tasker.identity", stale)

	got := identityOf(t, dir)
	if got == stale {
		t.Fatalf("Identity() = the stale id %s", stale)
	}
	wantConfig(t, dir, "tasker.identity", got)
	wantConfig(t, dir, "git-bug.identity")
}

// TestIdentityLastTaskerIdentityWins: of several tasker.identity values the
// last is used, as git config --get reads it, whichever board identity it
// names.
func TestIdentityLastTaskerIdentityWins(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	first := boardIdentity(t, dir)
	git(t, dir, "config", "user.name", "Second User")
	git(t, dir, "config", "user.email", "second@example.com")
	second := boardIdentity(t, dir)
	if first == second {
		t.Fatalf("both board identities are %s", first)
	}
	stale := strings.Repeat("cd", 32)

	for _, c := range []struct {
		name        string
		order, want []string
	}{
		{"second last", []string{first, second}, []string{second}},
		{"first last", []string{second, first}, []string{first}},
	} {
		t.Run(c.name, func(t *testing.T) {
			git(t, dir, "config", "--replace-all", "tasker.identity", stale)
			for _, id := range c.order {
				git(t, dir, "config", "--add", "tasker.identity", id)
			}
			if got := identityOf(t, dir); got != c.want[0] {
				t.Errorf("Identity() = %s, want the last tasker.identity %s", got, c.want[0])
			}
			if n := identityCount(t, dir); n != 2 {
				t.Errorf("board holds %d identities, want the two", n)
			}
		})
	}
}

// TestTaskerNewInAGitBugRepoActsAsTheGitBugUser: a task created in a git-bug
// repository is authored by the identity git-bug acts as.
func TestTaskerNewInAGitBugRepoActsAsTheGitBugUser(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "In git-bug", "")
	want := configuredIdentity(t, dir, "git-bug.identity")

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

// TestIdentityStillCreatedWhenConfigNamesNothing: a git-bug.identity found
// neither on the board nor under refs/identities is passed over for a new
// identity, named in tasker.identity; git-bug.identity is left alone.
func TestIdentityStillCreatedWhenConfigNamesNothing(t *testing.T) {
	t.Parallel()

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
	wantConfig(t, dir, "tasker.identity", got)
	wantConfig(t, dir, "git-bug.identity", stale)
}

// TestIdentityReadsGitBugIdentityAsGitDoes: of several git-bug.identity
// values the last counts, and one that is no id counts as unset. The setting
// is the user's, so it is left as it is.
func TestIdentityReadsGitBugIdentityAsGitDoes(t *testing.T) {
	t.Parallel()

	stale := strings.Repeat("ab", 32)
	for _, c := range []struct {
		name    string
		values  func(own string) []string
		wantOwn bool
	}{
		{"own last", func(own string) []string { return []string{stale, own} }, true},
		{"own twice", func(own string) []string { return []string{own, own} }, true},
		{"unknown last", func(own string) []string { return []string{own, stale} }, false},
		{"no id last", func(own string) []string { return []string{own, "nonsense"} }, false},
		{"no id", func(string) []string { return []string{"nonsense"} }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			gitbugtest.Ticket(t, dir, "In git-bug", "")
			own := configuredIdentity(t, dir, "git-bug.identity")
			values := c.values(own)
			git(t, dir, "config", "--unset-all", "git-bug.identity")
			for _, v := range values {
				git(t, dir, "config", "--add", "git-bug.identity", v)
			}

			got := identityOf(t, dir)
			if (got == own) != c.wantOwn {
				t.Errorf("Identity() = %s, git-bug's is %s; want it used: %v", got, own, c.wantOwn)
			}
			wantConfig(t, dir, "tasker.identity", got)
			wantConfig(t, dir, "git-bug.identity", values...)
		})
	}
}

// TestIdentityKeepsAnotherGitBugIdentity: a board-only git-bug.identity is
// moved to tasker.identity, but not when that would drop another value too.
func TestIdentityKeepsAnotherGitBugIdentity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	onBoard := boardIdentity(t, dir)
	other := strings.Repeat("ab", 32)
	git(t, dir, "config", "--add", "git-bug.identity", other)
	git(t, dir, "config", "--add", "git-bug.identity", onBoard)

	if got := identityOf(t, dir); got != onBoard {
		t.Errorf("Identity() = %s, want the board's %s", got, onBoard)
	}
	wantConfig(t, dir, "tasker.identity", onBoard)
	wantConfig(t, dir, "git-bug.identity", other, onBoard)
}
