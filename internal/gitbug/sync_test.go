package gitbug

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/testrepo"
)

const originTracking = "refs/tasker/remotes/origin/data"

// syncOK syncs dir with its default remote and fails the test on an error.
func syncOK(t *testing.T, dir string) SyncResult {
	t.Helper()
	res, err := Sync(dir, SyncOptions{Stderr: &bytes.Buffer{}})
	if err != nil {
		t.Fatalf("Sync(%s): %v", dir, err)
	}
	return res
}

// onSyncRound sets duringSyncRound for the test.
func onSyncRound(t *testing.T, f func(round int)) {
	t.Helper()
	duringSyncRound = f
	t.Cleanup(func() { duringSyncRound = nil })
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
	a := newClone(t, newRemote(t))
	writeTask(t, a, "A")
	syncOK(t, a)
	wantResult(t, syncOK(t, a), nil, nil, nil)
}

func TestSyncBehindFastForwards(t *testing.T) {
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

func TestSyncDivergedChangesNothing(t *testing.T) {
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "shared")
	syncOK(t, a)
	syncOK(t, b)
	ta := writeTask(t, a, "A")
	syncOK(t, a)
	tb := writeTask(t, b, "B")
	bBoard, rBoard, aBoard := refOf(t, b, boardRefName), refOf(t, remote, boardRefName), refOf(t, a, boardRefName)

	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	var d *DivergedError
	if !errors.As(err, &d) || !errors.Is(err, ErrDiverged) {
		t.Fatalf("err = %v, want a DivergedError", err)
	}
	if !slices.Equal(d.HereOnly, []string{tb}) || !slices.Equal(d.RemoteOnly, []string{ta}) || d.Remote != "origin" {
		t.Errorf("DivergedError = %+v, want here [%s], remote [%s]", d, tb, ta)
	}
	if want := "tasker: this board and origin's have both changed since they last matched"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
	if got := refOf(t, b, boardRefName); got != bBoard {
		t.Errorf("B's board moved to %s", got)
	}
	if got := refOf(t, remote, boardRefName); got != rBoard {
		t.Errorf("the remote moved to %s", got)
	}
	if got := refOf(t, a, boardRefName); got != aBoard {
		t.Errorf("A's board moved to %s", got)
	}
	if got := refOf(t, b, originTracking); got != rBoard {
		t.Errorf("tracking = %q, want the remote board %q", got, rBoard)
	}
}

func TestSyncDivergedUnrelatedChains(t *testing.T) {
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	ta := writeTask(t, a, "A")
	tb := writeTask(t, b, "B")
	syncOK(t, a)
	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	var d *DivergedError
	if !errors.As(err, &d) {
		t.Fatalf("err = %v, want a DivergedError", err)
	}
	if !slices.Equal(d.HereOnly, []string{tb}) || !slices.Equal(d.RemoteOnly, []string{ta}) {
		t.Errorf("DivergedError = %+v, want here [%s], remote [%s]", d, tb, ta)
	}
}

func TestSyncRetriesWhenTheRemoteMoves(t *testing.T) {
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	writeTask(t, b, "B")
	var c string
	rounds := 0
	onSyncRound(t, func(round int) {
		rounds++
		if round != 1 {
			return
		}
		board := refOf(t, b, boardRefName)
		c = commitOn(t, b, board, board)
		runGit(t, b, "push", "origin", c+":"+boardRefName)
	})
	res := syncOK(t, b)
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
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	id := writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	editTask(t, a, id, "A2")
	syncOK(t, a)
	rounds := 0
	onSyncRound(t, func(int) {
		rounds++
		fetched := refOf(t, b, originTracking)
		x := commitOn(t, b, fetched, fetched)
		runGit(t, b, "update-ref", boardRefName, x)
		y := commitOn(t, b, fetched, x)
		runGit(t, b, "push", "origin", y+":"+boardRefName)
	})
	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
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
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	id := writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	editTask(t, a, id, "A2")
	syncOK(t, a)
	var local string
	onSyncRound(t, func(round int) {
		if round == 1 {
			local = writeTask(t, b, "B")
		}
	})
	before := refOf(t, remote, boardRefName)
	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	var d *DivergedError
	if !errors.As(err, &d) {
		t.Fatalf("err = %v, want a DivergedError", err)
	}
	if !slices.Equal(d.HereOnly, []string{local}) || !slices.Equal(d.RemoteOnly, []string{id}) {
		t.Errorf("DivergedError = %+v, want here [%s], remote [%s]", d, local, id)
	}
	if got := refOf(t, remote, boardRefName); got != before {
		t.Errorf("the remote moved to %s", got)
	}
}

func TestSyncLeftoverTrackingRefWithNoRemoteBoardPushes(t *testing.T) {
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
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	id := writeTask(t, a, "A")
	testrepo.MakeNewer(t, a, id)
	runGit(t, a, "push", "origin", boardRefName+":"+boardRefName)
	wantReceived(t, syncOK(t, b), id)
}

func TestSyncLeavesOtherRefsAlone(t *testing.T) {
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
	b := newClone(t, filepath.Join(t.TempDir(), "missing"))
	writeTask(t, b, "B")
	before := refsUnder(t, b, "refs/")
	var stderr bytes.Buffer
	_, err := Sync(b, SyncOptions{Stderr: &stderr})
	if err == nil || !strings.HasPrefix(err.Error(), "tasker: ") {
		t.Fatalf("err = %v, want a tasker: error", err)
	}
	if !strings.Contains(err.Error(), "git fetch origin:") {
		t.Errorf("err = %v, want git fetch origin:", err)
	}
	if !strings.Contains(stderr.String(), "fatal:") {
		t.Errorf("stderr = %q, want git's message", stderr.String())
	}
	if after := refsUnder(t, b, "refs/"); after != before {
		t.Errorf("refs changed:\nbefore %s\nafter  %s", before, after)
	}
}

func TestSyncRemoteChoice(t *testing.T) {
	b := newClone(t, newRemote(t))
	writeTask(t, b, "B")
	onSyncRound(t, func(int) { t.Error("a round ran") })
	_, err := Sync(b, SyncOptions{Remote: "nope", Stderr: &bytes.Buffer{}})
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

// Sync records no clocks: the next board open witnesses the received ones,
// and that is what this test guards.
func TestWriteAfterSyncOrdersAfterReceivedEdits(t *testing.T) {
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

func TestSyncPushesTheCommitItRelated(t *testing.T) {
	remote := newRemote(t)
	a := newClone(t, remote)
	first := writeTask(t, a, "first")
	related := refOf(t, a, boardRefName)
	var second string
	onSyncRound(t, func(round int) {
		if round == 1 {
			second = writeTask(t, a, "second")
		}
	})
	res := syncOK(t, a)
	wantSent(t, res, first)
	if got := refOf(t, remote, boardRefName); got != related {
		t.Errorf("remote board = %q, want the related commit %q", got, related)
	}
	if got := refOf(t, a, originTracking); got != related {
		t.Errorf("tracking = %q, want %q", got, related)
	}
	duringSyncRound = nil
	wantSent(t, syncOK(t, a), second)
	if got, want := refOf(t, remote, boardRefName), refOf(t, a, boardRefName); got != want {
		t.Errorf("remote board = %q, want %q", got, want)
	}
}

func TestSyncQuietOnSuccess(t *testing.T) {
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
	if runtime.GOOS == "windows" {
		t.Skip("the pre-receive hook is a shell script")
	}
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
	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "X")
	syncOK(t, a)
	y := writeTask(t, a, "Y")
	board := refOf(t, a, boardRefName)
	var z string
	onSyncRound(t, func(round int) {
		// The hook runs after the round read the board, so Z waits for round 2.
		if round == 1 {
			runGit(t, a, "update-ref", originTracking, board)
			z = writeTask(t, a, "Z")
		}
	})
	res := syncOK(t, a)
	wantSent(t, res, y, z)
	if got := refOf(t, remote, boardRefName); got != refOf(t, a, boardRefName) {
		t.Errorf("remote board = %q, want the local board", got)
	}
}

// A push that landed and then could not be recorded is a PartialSyncError
// that names what went out.
func TestSyncLandedButUnrecorded(t *testing.T) {
	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "X")
	syncOK(t, a)
	y := writeTask(t, a, "Y")
	lock := filepath.Join(a, ".git", "refs", "tasker", "remotes", "origin", "data.lock")
	onSyncRound(t, func(int) {
		if err := os.WriteFile(lock, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	})
	t.Cleanup(func() { _ = os.Remove(lock) })
	_, err := Sync(a, SyncOptions{Stderr: &bytes.Buffer{}})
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
	a := newClone(t, newRemote(t))
	writeTask(t, a, "X")
	syncOK(t, a)
	y := writeTask(t, a, "Y")
	onSyncRound(t, func(int) {
		for _, line := range strings.Split(refsUnder(t, a, "refs/tasker/sync/"), "\n") {
			_, ref, _ := strings.Cut(line, " ")
			lock := filepath.Join(a, ".git", filepath.FromSlash(ref)+".lock")
			if err := os.WriteFile(lock, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Remove(lock) })
		}
	})
	res := syncOK(t, a)
	wantSent(t, res, y)
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "could not remove scratch refs: git update-ref -d refs/tasker/sync/") {
		t.Errorf("warnings = %q, want one about the scratch refs", res.Warnings)
	}
}

// A sync whose context is cancelled before its push stops, sends nothing and
// leaves no scratch refs.
func TestSyncInterruptedCleansUp(t *testing.T) {
	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "X")
	syncOK(t, a)
	before := refOf(t, remote, boardRefName)
	writeTask(t, a, "Y")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	onSyncRound(t, func(int) { cancel() })
	_, err := Sync(a, SyncOptions{Stderr: &bytes.Buffer{}, Context: ctx})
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
	a := newClone(t, newRemote(t))
	writeTask(t, a, "X")
	syncOK(t, a)
	y := writeTask(t, a, "Y")
	board := refOf(t, a, boardRefName)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Round 1's push lands but its record loses a race, and Z leaves round 2
	// a push of its own to make when the interrupt comes.
	onSyncRound(t, func(round int) {
		switch round {
		case 1:
			runGit(t, a, "update-ref", originTracking, board)
			writeTask(t, a, "Z")
		case 2:
			cancel()
		}
	})
	_, err := Sync(a, SyncOptions{Stderr: &bytes.Buffer{}, Context: ctx})
	var p *PartialSyncError
	if !errors.As(err, &p) || !errors.Is(err, ErrSyncInterrupted) {
		t.Fatalf("err = %v, want a PartialSyncError for ErrSyncInterrupted", err)
	}
	wantSent(t, p.Result, y)
}

// A sync that gives up after its pushes landed still says what they sent.
func TestSyncKeptChangingAfterPushesIsPartial(t *testing.T) {
	a := newClone(t, newRemote(t))
	writeTask(t, a, "X")
	syncOK(t, a)
	sent := []string{writeTask(t, a, "Y")}
	// Every round's record loses a race, and a new task leaves the next round
	// a push to make.
	onSyncRound(t, func(round int) {
		runGit(t, a, "update-ref", originTracking, refOf(t, a, boardRefName))
		if round < maxSyncRounds {
			sent = append(sent, writeTask(t, a, fmt.Sprintf("T%d", round)))
		}
	})
	_, err := Sync(a, SyncOptions{Stderr: &bytes.Buffer{}})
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
	remote := newRemote(t)
	a := newClone(t, remote)
	writeTask(t, a, "X")
	syncOK(t, a)
	y := writeTask(t, a, "Y")
	board := refOf(t, a, boardRefName)
	onSyncRound(t, func(round int) {
		if round == 1 {
			runGit(t, a, "update-ref", originTracking, board)
		}
	})
	res := syncOK(t, a)
	wantSent(t, res, y)
	if got := refOf(t, remote, boardRefName); got != board {
		t.Errorf("remote board = %q, want %q", got, board)
	}
	if got := refOf(t, a, originTracking); got != board {
		t.Errorf("tracking = %q, want %q", got, board)
	}
}

func TestSyncCleansScratchAfterRefusals(t *testing.T) {
	t.Run("hook refusal", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("the pre-receive hook is a shell script")
		}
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
	t.Run("diverged", func(t *testing.T) {
		remote := newRemote(t)
		a, b := newClone(t, remote), newClone(t, remote)
		writeTask(t, a, "shared")
		syncOK(t, a)
		syncOK(t, b)
		writeTask(t, a, "A")
		syncOK(t, a)
		writeTask(t, b, "B")
		if _, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}}); !errors.Is(err, ErrDiverged) {
			t.Fatalf("err = %v, want ErrDiverged", err)
		}
		if got := refsUnder(t, b, "refs/tasker/sync/"); got != "" {
			t.Errorf("scratch refs left after a diverged refusal: %q", got)
		}
	})
}

// onSyncPush sets afterSyncPush for the test; f runs once.
func onSyncPush(t *testing.T, f func()) {
	t.Helper()
	afterSyncPush = func() {
		afterSyncPush = nil
		f()
	}
	t.Cleanup(func() { afterSyncPush = nil })
}

// A push that lands, loses its record and then finds the remote moved on
// fast-forwards in the next round; the result names both (g1/7caa9ae).
func TestSyncPushThenFastForwardReportsBoth(t *testing.T) {
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "X")
	syncOK(t, a)
	syncOK(t, b)
	y := writeTask(t, a, "Y")
	var z string
	onSyncPush(t, func() {
		runGit(t, a, "update-ref", originTracking, refOf(t, a, boardRefName))
		syncOK(t, b)
		z = writeTask(t, b, "Z")
		syncOK(t, b)
	})
	res := syncOK(t, a)
	wantResult(t, res, []string{z}, []string{y}, nil)
	if got, want := refOf(t, a, boardRefName), refOf(t, remote, boardRefName); got != want {
		t.Errorf("A's board = %q, want the remote's %q", got, want)
	}
}

// failCloseSyncRepo makes closing the sync's repository fail.
func failCloseSyncRepo(t *testing.T) {
	t.Helper()
	closeSyncRepo = func(r repository.Repo) error {
		_ = r.Close()
		return errors.New("close failed")
	}
	t.Cleanup(func() { closeSyncRepo = func(r repository.Repo) error { return r.Close() } })
}

// A close error after a push landed still says what went out (t9/f0d31a3).
func TestSyncCloseErrorAfterPushIsPartial(t *testing.T) {
	a := newClone(t, newRemote(t))
	x := writeTask(t, a, "X")
	failCloseSyncRepo(t)
	_, err := Sync(a, SyncOptions{Stderr: &bytes.Buffer{}})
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
	a := newClone(t, newRemote(t))
	writeTask(t, a, "X")
	syncOK(t, a)
	failCloseSyncRepo(t)
	_, err := Sync(a, SyncOptions{Stderr: &bytes.Buffer{}})
	var p *PartialSyncError
	if err == nil || errors.As(err, &p) {
		t.Fatalf("err = %v, want a plain close error", err)
	}
}
