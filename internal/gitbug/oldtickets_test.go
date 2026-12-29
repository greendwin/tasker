package gitbug

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbugtest"
)

// gitBugRemote is a bare repository holding n git-bug tickets and no board,
// with the clone that pushed them and the tickets' ids.
func gitBugRemote(t *testing.T, n int) (remote, old string, ids []string) {
	t.Helper()
	remote = newRemote(t)
	old = newClone(t, remote)
	for range n {
		ids = append(ids, gitbugtest.Ticket(t, old, "Old", ""))
	}
	pushOld(t, old)
	return remote, old, ids
}

// pushOld sends old's git-bug refs to its origin.
func pushOld(t *testing.T, old string) {
	t.Helper()
	runGit(t, old, "push", "--quiet", "origin", "refs/bugs/*:refs/bugs/*", "refs/identities/*:refs/identities/*")
}

// importFromOrigin does what the refused sync says to do.
func importFromOrigin(t *testing.T, dir string) {
	t.Helper()
	runGit(t, dir, "fetch", "--quiet", "origin", "+refs/bugs/*:refs/remotes/origin/bugs/*",
		"+refs/identities/*:refs/remotes/origin/identities/*")
	importMove(t, dir)
}

// wantOldTickets syncs dir and wants it refused over missing tickets, with
// nothing sent and no ref left behind.
func wantOldTickets(t *testing.T, dir, remote string, missing int) error {
	t.Helper()
	res, err := Sync(dir, SyncOptions{Stderr: &bytes.Buffer{}})
	var o *OldTicketsError
	if !errors.Is(err, ErrOldTickets) || !errors.As(err, &o) || o.Remote != "origin" || o.Missing != missing {
		t.Fatalf("Sync = %+v, %v; want %d missing tickets", res, err, missing)
	}
	if got := refsUnder(t, remote, "refs/tasker"); got != "" {
		t.Errorf("the remote got a board: %s", got)
	}
	if got := refsUnder(t, dir, "refs/tasker/sync") + refsUnder(t, dir, "refs/tasker/remotes"); got != "" {
		t.Errorf("refs left behind: %s", got)
	}
	return err
}

func TestSyncRefusesMissingOldTickets(t *testing.T) {
	t.Parallel()

	remote, _, _ := gitBugRemote(t, 2)
	dir := newClone(t, remote)
	writeTask(t, dir, "New")
	err := wantOldTickets(t, dir, remote, 2)
	want := `tasker: origin has 2 git-bug tickets that are not on this board, so nothing was sent.

To import them:
    git fetch origin "+refs/bugs/*:refs/remotes/origin/bugs/*" "+refs/identities/*:refs/remotes/origin/identities/*"
    tasker upgrade --move

Then sync again. --move also deletes this clone's git-bug refs, after a backup; origin's are not touched.`
	if err.Error() != want {
		t.Errorf("error:\n%s\nwant:\n%s", err, want)
	}
}

func TestSyncRefusesOldTicketsWithoutABoard(t *testing.T) {
	t.Parallel()

	remote, _, _ := gitBugRemote(t, 1)
	err := wantOldTickets(t, newClone(t, remote), remote, 1)
	want := "tasker: origin has 1 git-bug ticket that is not on this board, so nothing was sent.\n\nTo import it:\n"
	if !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error = %q, want prefix %q", err, want)
	}
}

func TestSyncOldTicketsSomeImported(t *testing.T) {
	t.Parallel()

	remote, old, _ := gitBugRemote(t, 1)
	dir := newClone(t, remote)
	importFromOrigin(t, dir)
	gitbugtest.Ticket(t, old, "Later", "")
	pushOld(t, old)
	wantOldTickets(t, dir, remote, 1)
}

func TestSyncOldTicketsAllImported(t *testing.T) {
	t.Parallel()

	remote, old, ids := gitBugRemote(t, 2)
	dir := newClone(t, remote)
	importFromOrigin(t, dir)
	// A newer git-bug edit to an imported ticket is not noticed.
	gitbugtest.Comment(t, old, ids[0], "later")
	pushOld(t, old)
	before := refsUnder(t, remote, "refs/bugs")
	wantSent(t, syncOK(t, dir), ids...)
	if got := refsUnder(t, remote, "refs/bugs"); got != before {
		t.Errorf("the remote's old refs changed:\n%s\nwas:\n%s", got, before)
	}
}

// Only refs/bugs/<64 hex> is a ticket: a branch-like name there, the same
// path deeper in another ref, and identities alone are not.
func TestSyncIgnoresOtherBugsRefs(t *testing.T) {
	t.Parallel()

	remote, old, ids := gitBugRemote(t, 1)
	runGit(t, old, "push", "--quiet", "origin", ":refs/bugs/"+ids[0])
	runGit(t, old, "push", "--quiet", "origin", "refs/bugs/"+ids[0]+":refs/bugs/main",
		"refs/bugs/"+ids[0]+":refs/heads/refs/bugs/"+ids[0])
	dir := newClone(t, remote)
	id := writeTask(t, dir, "New")
	wantSent(t, syncOK(t, dir), id)
}

func TestSyncDoesNotAskARemoteWithABoard(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	dir := newClone(t, remote)
	writeTask(t, dir, "First")
	syncOK(t, dir)
	old := newClone(t, remote)
	gitbugtest.Ticket(t, old, "Old", "")
	pushOld(t, old)
	id := writeTask(t, dir, "Second")
	wantSent(t, syncOK(t, dir), id)
}
