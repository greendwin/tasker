package gitbug

import (
	"testing"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

// The board cannot keep a signed history, so a configured git-bug identity
// with one is not carried over: a new identity is used instead, named in
// tasker.identity, and git-bug.identity is left alone.
func TestIdentityWithSignedHistoryIsReplaced(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "In git-bug", "")
	signed := runGit(t, dir, "config", "git-bug.identity")
	head := runGit(t, dir, "rev-parse", "refs/identities/"+signed)
	runGit(t, dir, "update-ref", "refs/identities/"+signed, signedCommit(t, dir, head, pgpSig), head)

	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()

	got, err := r.Identity()
	if err != nil {
		t.Fatal(err)
	}
	if got == signed {
		t.Fatalf("Identity() = the signed %s, want a new one", signed)
	}
	if cfg := runGit(t, dir, "config", "tasker.identity"); cfg != got {
		t.Errorf("tasker.identity = %s, want the new %s", cfg, got)
	}
	if cfg := runGit(t, dir, "config", "git-bug.identity"); cfg != signed {
		t.Errorf("git-bug.identity = %s, want it left at %s", cfg, signed)
	}
	if h, err := r.BoardHeadForTest("identities", signed); err != nil || h != "" {
		t.Errorf("board identities/%s = %q, %v; want none", signed, h, err)
	}
}
