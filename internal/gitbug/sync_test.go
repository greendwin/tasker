package gitbug

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/testrepo"
)

const originTracking = "refs/tasker/remotes/origin/data"

// syncOK syncs dir with its default remote and fails the test on an error.
func syncOK(t *testing.T, dir string) SyncResult {
	t.Helper()
	return syncHooked(t, dir, syncHooks{})
}

// syncHooked is syncOK with hooks acting in the middle of the sync.
func syncHooked(t *testing.T, dir string, hooks syncHooks) SyncResult {
	t.Helper()
	res, err := Sync(dir, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}})
	if err != nil {
		t.Fatalf("Sync(%s): %v", dir, err)
	}
	return res
}

// useSSH makes dir's git run script as its ssh. sh reads the script: Linux
// refuses to run a file that a process another test just forked still has open
// for writing.
func useSSH(t *testing.T, dir, script string) {
	t.Helper()
	runGit(t, dir, "config", "core.sshCommand", "sh '"+script+"'")
	runGit(t, dir, "config", "ssh.variant", "ssh")
}

// refsUnder lists the refs under prefix in dir with their commits.
func refsUnder(t *testing.T, dir, prefix string) string {
	t.Helper()
	return runGit(t, dir, "for-each-ref", "--format=%(objectname) %(refname)", prefix)
}

// commitOn makes a commit in dir with tree's tree and parent as its parent.
func commitOn(t *testing.T, dir, tree, parent string) string {
	t.Helper()
	return runGit(t, dir, "commit-tree", tree+"^{tree}", "-p", parent, "-m", "x")
}

// identityOf is the id of the one identity on dir's board.
func identityOf(t *testing.T, dir string) string {
	t.Helper()
	out := runGit(t, dir, "ls-tree", "-r", "--name-only", boardRefName, "identities/")
	path := strings.Split(out, "\n")[0]
	parts := strings.Split(path, "/")
	if len(parts) < 3 {
		t.Fatalf("no identity on the board: %q", out)
	}
	return parts[2]
}

// wantResult checks a sync result against the tasks it received, sent and
// merged; Landed must be true exactly when any list is non-empty.
func wantResult(t *testing.T, res SyncResult, received, sent, merged []string) {
	t.Helper()
	for _, l := range [][]string{received, sent, merged} {
		slices.Sort(l)
	}
	landed := len(received)+len(sent)+len(merged) > 0
	if res.Remote != "origin" || !slices.Equal(res.Received, received) || !slices.Equal(res.Sent, sent) ||
		!slices.Equal(res.Merged, merged) || res.Landed != landed {
		t.Fatalf("Sync = %+v, want received %v, sent %v, merged %v, landed %v, remote origin",
			res, received, sent, merged, landed)
	}
}

func wantSent(t *testing.T, res SyncResult, ids ...string) {
	t.Helper()
	wantResult(t, res, nil, ids, nil)
}

func wantReceived(t *testing.T, res SyncResult, ids ...string) {
	t.Helper()
	wantResult(t, res, ids, nil, nil)
}

func TestSyncFirstPush(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	id := writeTask(t, a, "A")
	wantSent(t, syncOK(t, a), id)
	board := refOf(t, a, boardRefName)
	if got := refOf(t, remote, boardRefName); got != board {
		t.Errorf("remote board = %q, want %q", got, board)
	}
	if got := refOf(t, a, originTracking); got != board {
		t.Errorf("tracking = %q, want %q", got, board)
	}
}

func TestSyncFreshCloneFastForwards(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	id := writeTask(t, a, "A")
	syncOK(t, a)
	wantReceived(t, syncOK(t, b), id)
	want := refOf(t, remote, boardRefName)
	if got := refOf(t, b, boardRefName); got != want {
		t.Errorf("board = %q, want %q", got, want)
	}
	if got := refOf(t, b, originTracking); got != want {
		t.Errorf("tracking = %q, want %q", got, want)
	}
}

func TestSyncUpToDate(t *testing.T) {
	t.Parallel()

	a := newClone(t, newRemote(t))
	writeTask(t, a, "A")
	syncOK(t, a)
	wantResult(t, syncOK(t, a), nil, nil, nil)
}

func TestSyncBehindFastForwards(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	id := writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	editTask(t, a, id, "A2")
	syncOK(t, a)
	wantReceived(t, syncOK(t, b), id)
	want := refOf(t, remote, boardRefName)
	if got := refOf(t, b, boardRefName); got != want {
		t.Errorf("board = %q, want %q", got, want)
	}
	if got := refOf(t, b, originTracking); got != want {
		t.Errorf("tracking = %q, want %q", got, want)
	}
}

func TestSyncAheadPushes(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	id := writeTask(t, b, "B")
	wantSent(t, syncOK(t, b), id)
	board := refOf(t, b, boardRefName)
	if got := refOf(t, remote, boardRefName); got != board {
		t.Errorf("remote board = %q, want %q", got, board)
	}
	if got := refOf(t, b, originTracking); got != board {
		t.Errorf("tracking = %q, want %q", got, board)
	}
}

func TestSyncRetriesWhenTheRemoteMoves(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	writeTask(t, b, "B")
	var c string
	rounds := 0
	hooks := syncHooks{round: func(round int) {
		rounds++
		if round != 1 {
			return
		}
		board := refOf(t, b, boardRefName)
		c = commitOn(t, b, board, board)
		runGit(t, b, "push", "origin", c+":"+boardRefName)
	}}
	res := syncHooked(t, b, hooks)
	if rounds != 2 {
		t.Errorf("%d rounds ran, want 2", rounds)
	}
	if !res.Landed || len(res.Sent) != 0 || len(res.Merged) != 0 {
		t.Errorf("Sync = %+v, want a fast-forward", res)
	}
	if got := refOf(t, b, boardRefName); got != c {
		t.Errorf("B's board = %q, want C %q", got, c)
	}
}

func TestSyncGivesUpAfterThreeRounds(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	id := writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	editTask(t, a, id, "A2")
	syncOK(t, a)
	rounds := 0
	hooks := syncHooks{round: func(int) {
		rounds++
		fetched := refOf(t, b, originTracking)
		x := commitOn(t, b, fetched, fetched)
		runGit(t, b, "update-ref", boardRefName, x)
		y := commitOn(t, b, fetched, x)
		runGit(t, b, "push", "origin", y+":"+boardRefName)
	}}
	_, err := Sync(b, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}})
	if !errors.Is(err, ErrSyncKeptChanging) {
		t.Fatalf("err = %v, want ErrSyncKeptChanging", err)
	}
	want := "tasker: the board kept changing on origin or here during sync; run tasker sync again"
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
	if rounds != 3 {
		t.Errorf("%d rounds ran, want 3", rounds)
	}
}

func TestSyncLocalWriteBeforeFastForward(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	id := writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	editTask(t, a, id, "A2")
	syncOK(t, a)
	var local string
	hooks := syncHooks{round: func(round int) {
		if round == 1 {
			local = writeTask(t, b, "B")
		}
	}}
	// The fast-forward loses to the write, and the next round merges.
	wantResult(t, syncHooked(t, b, hooks), []string{id}, []string{local}, nil)
	if got, want := refOf(t, remote, boardRefName), refOf(t, b, boardRefName); got != want {
		t.Errorf("remote board = %q, want B's %q", got, want)
	}
}

func TestSyncLeftoverTrackingRefWithNoRemoteBoardPushes(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	runGit(t, remote, "update-ref", "-d", boardRefName)
	id := writeTask(t, a, "B")
	board := refOf(t, a, boardRefName)
	unrelated := runGit(t, a, "commit-tree", board+"^{tree}", "-m", "unrelated")
	runGit(t, a, "update-ref", originTracking, unrelated)

	res := syncOK(t, a)
	if !slices.Contains(res.Sent, id) {
		t.Fatalf("Sync = %+v, want %s sent", res, id)
	}
	if got := refOf(t, a, originTracking); got != board {
		t.Errorf("tracking = %q, want A's board %q", got, board)
	}
	if got := refOf(t, remote, boardRefName); got != board {
		t.Errorf("remote board = %q, want %q", got, board)
	}
}

func TestSyncRemoteNeedsNewerIdentity(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	testrepo.MakeNewerIdentity(t, a, identityOf(t, a))
	runGit(t, a, "push", "origin", boardRefName+":"+boardRefName)

	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	if !errors.Is(err, ErrRemoteNeedsNewer) {
		t.Fatalf("err = %v, want ErrRemoteNeedsNewer", err)
	}
	want := "tasker: origin's board needs a newer tasker; upgrade tasker and sync again"
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
	if got := refOf(t, b, boardRefName); got != "" {
		t.Errorf("B's board = %q, want none", got)
	}
}

func TestSyncReceivesANewerTask(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	id := writeTask(t, a, "A")
	testrepo.MakeNewer(t, a, id)
	runGit(t, a, "push", "origin", boardRefName+":"+boardRefName)
	wantReceived(t, syncOK(t, b), id)
}

func TestSyncLeavesOtherRefsAlone(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	runGit(t, a, "push", "origin", boardRefName+":refs/tasker/other")

	runGit(t, b, "config", "fetch.prune", "true")
	runGit(t, b, "config", "--add", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	runGit(t, b, "config", "--add", "remote.origin.fetch", "+refs/tasker/*:refs/mirror/*")
	empty := runGit(t, b, "hash-object", "-t", "tree", "-w", "--stdin")
	main := runGit(t, b, "commit-tree", empty, "-m", "main")
	runGit(t, b, "update-ref", "refs/heads/main", main)
	runGit(t, b, "update-ref", "refs/remotes/origin/stale", main)
	before := refsUnder(t, b, "refs/heads/") + refsUnder(t, b, "refs/remotes/")

	syncOK(t, b)
	if after := refsUnder(t, b, "refs/heads/") + refsUnder(t, b, "refs/remotes/"); after != before {
		t.Errorf("refs changed:\nbefore %s\nafter  %s", before, after)
	}
	if got := refsUnder(t, b, "refs/mirror/"); got != "" {
		t.Errorf("refs/mirror/ written: %s", got)
	}
	if got := refsUnder(t, b, "refs/tasker/sync/"); got != "" {
		t.Errorf("scratch refs left: %s", got)
	}
	if got := refsUnder(t, b, "refs/tasker/other"); got != "" {
		t.Errorf("refs/tasker/other fetched: %s", got)
	}
}

func TestSyncLeavesOtherSyncsScratch(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	tip := refOf(t, b, boardRefName)
	runGit(t, b, "update-ref", "refs/tasker/sync/origin/data", tip)
	runGit(t, b, "update-ref", "refs/tasker/sync/other/data", tip)

	syncOK(t, b)
	want := tip + " refs/tasker/sync/origin/data\n" + tip + " refs/tasker/sync/other/data"
	if got := refsUnder(t, b, "refs/tasker/sync/"); got != want {
		t.Errorf("scratch refs = %q, want %q", got, want)
	}
}

func TestSyncUnreachableRemoteChangesNothing(t *testing.T) {
	t.Parallel()

	b := newClone(t, filepath.Join(t.TempDir(), "missing"))
	writeTask(t, b, "B")
	before := refsUnder(t, b, "refs/")
	var stderr bytes.Buffer
	_, err := Sync(b, SyncOptions{Stderr: &stderr})
	if err == nil || err.Error() != "tasker: origin was not found, or you have no access to it" {
		t.Fatalf("err = %v, want one clear line", err)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want nothing beside the error", stderr.String())
	}
	if after := refsUnder(t, b, "refs/"); after != before {
		t.Errorf("refs changed:\nbefore %s\nafter  %s", before, after)
	}
}

func TestSyncRemoteChoice(t *testing.T) {
	t.Parallel()

	b := newClone(t, newRemote(t))
	writeTask(t, b, "B")
	hooks := syncHooks{round: func(int) { t.Error("a round ran") }}
	_, err := Sync(b, SyncOptions{hooks: hooks, Remote: "nope", Stderr: &bytes.Buffer{}})
	if err == nil || !strings.Contains(err.Error(), `no remote named "nope"`) {
		t.Fatalf("err = %v, want the unknown-remote error", err)
	}
	if got := refsUnder(t, b, "refs/tasker/sync/"); got != "" {
		t.Errorf("scratch refs: %s", got)
	}
}

// titleOpsOf lists the titles the title operations of task id set, in the
// order the task's log holds them.
func titleOpsOf(t *testing.T, dir, id string) []string {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	cached, err := r.cache.Bugs().Resolve(t.Context(), entity.Id(id))
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, op := range cached.Snapshot().Operations {
		if st, ok := op.(*bug.SetTitleOperation); ok {
			titles = append(titles, st.Title)
		}
	}
	return titles
}

// A fast-forward records no clocks, nor does opening the board: a write reads its
// task first, which witnesses the received ones, and that is what this test
// guards. TestMergeOrdersAfterUnreadLocalEdits does it for the merges.
func TestWriteAfterSyncOrdersAfterReceivedEdits(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	b := newClone(t, remote)
	id := writeTask(t, a, "X")
	syncOK(t, a)
	syncOK(t, b)

	editTask(t, a, id, "edit in A")
	syncOK(t, a)
	if res := syncOK(t, b); len(res.Received) == 0 {
		t.Fatalf("B's sync = %+v, want received", res)
	}
	editTask(t, b, id, "edit in B")
	syncOK(t, b)
	syncOK(t, a)

	want := []string{"edit in A", "edit in B"}
	if got := titleOpsOf(t, b, id); !slices.Equal(got, want) {
		t.Errorf("B lists %v, want %v", got, want)
	}
	if got := titleOpsOf(t, a, id); !slices.Equal(got, want) {
		t.Errorf("A lists %v, want %v", got, want)
	}
}

// A merge node comes after both of its sides, even when this repository got its
// own side from a remote and never read it: one timed before a parent makes the
// task unreadable, here and wherever it is pushed.
func TestMergeOrdersAfterUnreadLocalEdits(t *testing.T) {
	t.Parallel()

	one, two := newRemote(t), newRemote(t)
	a := newClone(t, one)
	id := writeTask(t, a, "X")
	syncOK(t, a)

	// C has X from the start, and shares its edit of it through the other remote
	c := newClone(t, two)
	runGit(t, c, "fetch", "-q", one, "refs/tasker/data:refs/tasker/data")
	editTask(t, c, id, "edit in C")
	syncOK(t, c)

	b := newClone(t, one)
	runGit(t, b, "remote", "add", "two", two)
	syncOK(t, b)
	// has B start its clocks: missing ones are rebuilt from every task
	titleOpsOf(t, b, id)
	for i := range 10 {
		editTask(t, a, id, fmt.Sprintf("edit %d in A", i))
	}
	syncOK(t, a)

	// B gets the edits of A by a fast-forward, and then merges those of C
	syncOK(t, b)
	if _, err := Sync(b, SyncOptions{Remote: "two", Stderr: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}
	if got := titleOpsOf(t, b, id); len(got) != 11 {
		t.Errorf("B lists %d edits, want 11: %v", len(got), got)
	}
	syncOK(t, c)
	if got := titleOpsOf(t, c, id); len(got) != 11 {
		t.Errorf("C lists %d edits, want 11: %v", len(got), got)
	}
}

func TestSyncPushesTheCommitItRelated(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	first := writeTask(t, a, "first")
	related := refOf(t, a, boardRefName)
	var second string
	hooks := syncHooks{round: func(round int) {
		if round == 1 {
			second = writeTask(t, a, "second")
		}
	}}
	res := syncHooked(t, a, hooks)
	wantSent(t, res, first)
	if got := refOf(t, remote, boardRefName); got != related {
		t.Errorf("remote board = %q, want the related commit %q", got, related)
	}
	if got := refOf(t, a, originTracking); got != related {
		t.Errorf("tracking = %q, want %q", got, related)
	}
	wantSent(t, syncOK(t, a), second)
	if got, want := refOf(t, remote, boardRefName), refOf(t, a, boardRefName); got != want {
		t.Errorf("remote board = %q, want %q", got, want)
	}
}

func TestSyncQuietOnSuccess(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	var stderr bytes.Buffer
	for range 2 {
		if _, err := Sync(a, SyncOptions{Stderr: &stderr}); err != nil {
			t.Fatal(err)
		}
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want nothing", stderr.String())
	}
}

// refuseAllPushes installs a pre-receive hook on remote that declines every push.
func refuseAllPushes(t *testing.T, remote string) {
	t.Helper()
	hook := filepath.Join(remote, "hooks", "pre-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestSyncPushRefusedByHookKeepsGitsReason(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	refuseAllPushes(t, remote)
	a := newClone(t, remote)
	writeTask(t, a, "A")
	_, err := Sync(a, SyncOptions{Stderr: &bytes.Buffer{}})
	if err == nil {
		t.Fatal("Sync succeeded despite the refusing pre-receive hook")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "tasker: ") || strings.Count(msg, "tasker:") != 1 ||
		!strings.Contains(msg, "pre-receive hook declined") {
		t.Errorf("err = %q, want one tasker: prefix and git's hook reason", msg)
	}
	if got := refOf(t, a, originTracking); got != "" {
		t.Errorf("tracking = %q, want none", got)
	}
}

func TestSyncTrackingUpdateFailureNamesGitsReason(t *testing.T) {
	t.Parallel()

	a := newClone(t, newRemote(t))
	writeTask(t, a, "A")
	syncOK(t, a)
	writeTask(t, a, "A2")
	lock := filepath.Join(a, ".git", "refs", "tasker", "remotes", "origin", "data.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(lock) })
	_, err := Sync(a, SyncOptions{Stderr: &bytes.Buffer{}})
	if err == nil {
		t.Fatal("Sync succeeded with the tracking ref locked")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "tasker: git update-ref refs/tasker/remotes/origin/data: exited") ||
		!strings.Contains(msg, ".lock") || strings.Count(msg, "tasker:") != 1 {
		t.Errorf("err = %q, want git's update-ref reason", msg)
	}
}

// A sync whose first push loses the tracking race and whose board then gains
// a task pushes twice; the result names what both pushes sent.
func TestSyncTwoPushesReportBoth(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "X")
	syncOK(t, a)
	y := writeTask(t, a, "Y")
	board := refOf(t, a, boardRefName)
	var z string
	hooks := syncHooks{round: func(round int) {
		// The hook runs after the round read the board, so Z waits for round 2.
		if round == 1 {
			runGit(t, a, "update-ref", originTracking, board)
			z = writeTask(t, a, "Z")
		}
	}}
	res := syncHooked(t, a, hooks)
	wantSent(t, res, y, z)
	if got := refOf(t, remote, boardRefName); got != refOf(t, a, boardRefName) {
		t.Errorf("remote board = %q, want the local board", got)
	}
}

// A push that landed and then could not be recorded is a PartialSyncError
// that names what went out.
func TestSyncLandedButUnrecorded(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "X")
	syncOK(t, a)
	y := writeTask(t, a, "Y")
	lock := filepath.Join(a, ".git", "refs", "tasker", "remotes", "origin", "data.lock")
	hooks := syncHooks{round: func(int) {
		if err := os.WriteFile(lock, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}}
	t.Cleanup(func() { _ = os.Remove(lock) })
	_, err := Sync(a, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}})
	var p *PartialSyncError
	if !errors.As(err, &p) {
		t.Fatalf("err = %v, want a *PartialSyncError", err)
	}
	wantSent(t, p.Result, y)
	msg := err.Error()
	if !strings.HasPrefix(msg, "tasker: could not record what was sent to origin: git update-ref "+originTracking+": exited 128: ") ||
		!strings.HasSuffix(msg, "; run tasker sync again") || strings.Count(msg, "tasker:") != 1 {
		t.Errorf("err = %q, want the record failure with git's reason", msg)
	}
	if got := refOf(t, remote, boardRefName); got != refOf(t, a, boardRefName) {
		t.Errorf("remote board = %q, want the local board", got)
	}
}

// A sync that landed stays a success when its scratch refs cannot be
// removed; the leftover is a warning.
func TestSyncCleanupFailureAfterLandingWarns(t *testing.T) {
	t.Parallel()

	a := newClone(t, newRemote(t))
	writeTask(t, a, "X")
	syncOK(t, a)
	y := writeTask(t, a, "Y")
	hooks := syncHooks{round: func(int) {
		for _, line := range strings.Split(refsUnder(t, a, "refs/tasker/sync/"), "\n") {
			_, ref, _ := strings.Cut(line, " ")
			lock := filepath.Join(a, ".git", filepath.FromSlash(ref)+".lock")
			if err := os.WriteFile(lock, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Remove(lock) })
		}
	}}
	res := syncHooked(t, a, hooks)
	wantSent(t, res, y)
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "could not remove scratch refs: git update-ref -d refs/tasker/sync/") {
		t.Errorf("warnings = %q, want one about the scratch refs", res.Warnings)
	}
}

// A sync whose context is cancelled before its push stops, sends nothing and
// leaves no scratch refs.
func TestSyncInterruptedCleansUp(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "X")
	syncOK(t, a)
	before := refOf(t, remote, boardRefName)
	writeTask(t, a, "Y")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hooks := syncHooks{round: func(int) { cancel() }}
	_, err := Sync(a, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}, Context: ctx})
	if !errors.Is(err, ErrSyncInterrupted) || err.Error() != "tasker: interrupted" {
		t.Fatalf("err = %v, want ErrSyncInterrupted", err)
	}
	var p *PartialSyncError
	if errors.As(err, &p) {
		t.Errorf("err is a PartialSyncError, but nothing was sent")
	}
	if got := refOf(t, remote, boardRefName); got != before {
		t.Errorf("remote board moved to %q", got)
	}
	if left := refsUnder(t, a, "refs/tasker/sync/"); left != "" {
		t.Errorf("scratch refs left: %q", left)
	}
}

// A sync interrupted after an earlier round's push landed says what went out.
func TestSyncInterruptedAfterPushIsPartial(t *testing.T) {
	t.Parallel()

	a := newClone(t, newRemote(t))
	writeTask(t, a, "X")
	syncOK(t, a)
	y := writeTask(t, a, "Y")
	board := refOf(t, a, boardRefName)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Round 1's push lands but its record loses a race, and Z leaves round 2
	// a push of its own to make when the interrupt comes.
	hooks := syncHooks{round: func(round int) {
		switch round {
		case 1:
			runGit(t, a, "update-ref", originTracking, board)
			writeTask(t, a, "Z")
		case 2:
			cancel()
		}
	}}
	_, err := Sync(a, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}, Context: ctx})
	var p *PartialSyncError
	if !errors.As(err, &p) || !errors.Is(err, ErrSyncInterrupted) {
		t.Fatalf("err = %v, want a PartialSyncError for ErrSyncInterrupted", err)
	}
	wantSent(t, p.Result, y)
}

// A sync that gives up after its pushes landed still says what they sent.
func TestSyncKeptChangingAfterPushesIsPartial(t *testing.T) {
	t.Parallel()

	a := newClone(t, newRemote(t))
	writeTask(t, a, "X")
	syncOK(t, a)
	sent := []string{writeTask(t, a, "Y")}
	// Every round's record loses a race, and a new task leaves the next round
	// a push to make.
	hooks := syncHooks{round: func(round int) {
		runGit(t, a, "update-ref", originTracking, refOf(t, a, boardRefName))
		if round < maxSyncRounds {
			sent = append(sent, writeTask(t, a, fmt.Sprintf("T%d", round)))
		}
	}}
	_, err := Sync(a, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}})
	var p *PartialSyncError
	if !errors.As(err, &p) {
		t.Fatalf("err = %v, want a *PartialSyncError", err)
	}
	if !strings.Contains(err.Error(), "kept changing") {
		t.Errorf("err = %q, want the kept-changing failure", err)
	}
	wantSent(t, p.Result, sent...)
}

func TestSyncSentThenTrackingRaceStillReportsSent(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "X")
	syncOK(t, a)
	y := writeTask(t, a, "Y")
	board := refOf(t, a, boardRefName)
	hooks := syncHooks{round: func(round int) {
		if round == 1 {
			runGit(t, a, "update-ref", originTracking, board)
		}
	}}
	res := syncHooked(t, a, hooks)
	wantSent(t, res, y)
	if got := refOf(t, remote, boardRefName); got != board {
		t.Errorf("remote board = %q, want %q", got, board)
	}
	if got := refOf(t, a, originTracking); got != board {
		t.Errorf("tracking = %q, want %q", got, board)
	}
}

func TestSyncCleansScratchAfterRefusals(t *testing.T) {
	t.Parallel()

	t.Run("hook refusal", func(t *testing.T) {
		remote := newRemote(t)
		a := newClone(t, remote)
		writeTask(t, a, "A")
		syncOK(t, a) // the remote now has a board, so the next fetch writes scratch refs
		refuseAllPushes(t, remote)
		writeTask(t, a, "B")
		if _, err := Sync(a, SyncOptions{Stderr: &bytes.Buffer{}}); err == nil {
			t.Fatal("Sync succeeded despite the refusing pre-receive hook")
		}
		if got := refsUnder(t, a, "refs/tasker/sync/"); got != "" {
			t.Errorf("scratch refs left after a refused push: %q", got)
		}
	})
	t.Run("merge", func(t *testing.T) {
		remote := newRemote(t)
		a, b := newClone(t, remote), newClone(t, remote)
		writeTask(t, a, "shared")
		syncOK(t, a)
		syncOK(t, b)
		writeTask(t, a, "A")
		syncOK(t, a)
		writeTask(t, b, "B")
		syncOK(t, b)
		if got := refsUnder(t, b, "refs/tasker/sync/"); got != "" {
			t.Errorf("scratch refs left after a merge: %q", got)
		}
	})
}

// A push that lands, loses its record and then finds the remote moved on
// fast-forwards in the next round; the result names both (g1/7caa9ae).
func TestSyncPushThenFastForwardReportsBoth(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "X")
	syncOK(t, a)
	syncOK(t, b)
	y := writeTask(t, a, "Y")
	var z string
	hooks := syncHooks{pushed: sync.OnceFunc(func() {
		runGit(t, a, "update-ref", originTracking, refOf(t, a, boardRefName))
		syncOK(t, b)
		z = writeTask(t, b, "Z")
		syncOK(t, b)
	})}
	res := syncHooked(t, a, hooks)
	wantResult(t, res, []string{z}, []string{y}, nil)
	if got, want := refOf(t, a, boardRefName), refOf(t, remote, boardRefName); got != want {
		t.Errorf("A's board = %q, want the remote's %q", got, want)
	}
}

// closeFails is a syncHooks.closeRepo that closes r and reports a failure.
func closeFails(r repository.Repo) error {
	_ = r.Close()
	return errors.New("close failed")
}

// A close error after a push landed still says what went out (t9/f0d31a3).
func TestSyncCloseErrorAfterPushIsPartial(t *testing.T) {
	t.Parallel()

	a := newClone(t, newRemote(t))
	x := writeTask(t, a, "X")
	hooks := syncHooks{closeRepo: closeFails}
	_, err := Sync(a, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}})
	var p *PartialSyncError
	if !errors.As(err, &p) {
		t.Fatalf("err = %v, want a *PartialSyncError", err)
	}
	wantSent(t, p.Result, x)
	if !strings.Contains(err.Error(), "close failed") {
		t.Errorf("err = %q, want the close failure", err)
	}
}

func TestSyncCloseErrorBeforeLandingIsPlain(t *testing.T) {
	t.Parallel()

	a := newClone(t, newRemote(t))
	writeTask(t, a, "X")
	syncOK(t, a)
	hooks := syncHooks{closeRepo: closeFails}
	_, err := Sync(a, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}})
	var p *PartialSyncError
	if err == nil || errors.As(err, &p) {
		t.Fatalf("err = %v, want a plain close error", err)
	}
}

// An interrupt that finds a merge failure keeps it, still an interrupt.
func TestInterruptedKeepsAMergeFailure(t *testing.T) {
	t.Parallel()

	if err := interrupted(errors.New("git killed")); err != ErrSyncInterrupted {
		t.Errorf("plain: err = %v, want ErrSyncInterrupted", err)
	}
	m := &MergeFailedError{Remote: "origin", Failed: []MergeFailure{{ID: "abc", Namespace: "bugs", Reason: "bad"}}}
	err := interrupted(fmt.Errorf("round: %w", m))
	var got *MergeFailedError
	if !errors.Is(err, ErrSyncInterrupted) || !errors.As(err, &got) || got != m {
		t.Errorf("err = %v, want ErrSyncInterrupted joined with the merge failure", err)
	}
}

// Serial: it sets the environment. An ssh ControlPersist master outlives git
// and keeps its standard error open: the fetch still succeeded.
func TestGitNetIgnoresAChildThatKeepsStderrOpen(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script as ssh")
	}
	remote := newRemote(t)
	script := filepath.Join(t.TempDir(), "ssh")
	pids := filepath.Join(t.TempDir(), "pids")
	body := "#!/bin/sh\nsleep 30 </dev/null >/dev/null &\necho $! >> '" + pids + "'\nfor last; do :; done\nexec sh -c \"$last\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		b, _ := os.ReadFile(pids)
		for _, pid := range strings.Fields(string(b)) {
			_ = exec.Command("kill", pid).Run()
		}
	})
	a := newClone(t, "ssh://h.invalid"+remote)
	useSSH(t, a, script)
	writeTask(t, a, "A")
	if res := syncOK(t, a); len(res.Sent) != 1 {
		t.Errorf("Sent = %v, want the task", res.Sent)
	}
}

// Git's standard error is a pipe, so git shows progress only when asked to.
func TestSyncShowsPushProgress(t *testing.T) {
	t.Parallel()

	a := newClone(t, newRemote(t))
	writeTask(t, a, "A")
	var stderr bytes.Buffer
	if _, err := Sync(a, SyncOptions{Stderr: &stderr, Progress: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "Writing objects") {
		t.Errorf("stderr = %q, want git's progress", stderr.String())
	}
}
