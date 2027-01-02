package gitbug

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository/repotest"

	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/testrepo"
)

// divergedPair makes two clones of one remote whose boards diverged: both
// hold a shared task, A has sent ta, and B has written tb.
func divergedPair(t *testing.T) (remote, a, b, shared, ta, tb string) {
	t.Helper()
	remote = newRemote(t)
	a, b = newClone(t, remote), newClone(t, remote)
	shared = writeTask(t, a, "shared")
	syncOK(t, a)
	syncOK(t, b)
	ta = writeTask(t, a, "A")
	syncOK(t, a)
	tb = writeTask(t, b, "B")
	return remote, a, b, shared, ta, tb
}

// addTopLevel commits onto dir's board a root with entries added: a name is
// a blob holding the content, dir/name a tree holding one such blob.
func addTopLevel(t *testing.T, dir string, entries map[string]string) {
	t.Helper()
	tip := refOf(t, dir, boardRefName)
	lines := runGit(t, dir, "ls-tree", tip)
	for path, content := range entries {
		blob := runGitIn(t, dir, content, "hash-object", "-w", "--stdin")
		line := "100644 blob " + blob + "\t" + path
		if folder, name, ok := strings.Cut(path, "/"); ok {
			sub := runGitIn(t, dir, "100644 blob "+blob+"\t"+name+"\n", "mktree")
			line = "040000 tree " + sub + "\t" + folder
		}
		lines += "\n" + line
	}
	root := runGitIn(t, dir, lines+"\n", "mktree")
	runGit(t, dir, "update-ref", boardRefName, commitOn(t, dir, root, tip), tip)
}

// selfOf is the identity tasker acts as in dir.
func selfOf(t *testing.T, dir string) string {
	t.Helper()
	return runGit(t, dir, "config", "tasker.identity")
}

func TestSyncMergeDifferentTasks(t *testing.T) {
	t.Parallel()

	remote, a, b, _, ta, tb := divergedPair(t)
	bTip, rTip := refOf(t, b, boardRefName), refOf(t, remote, boardRefName)

	wantResult(t, syncOK(t, b), []string{ta}, []string{tb}, nil)
	c := refOf(t, b, boardRefName)
	if got, want := runGit(t, b, "rev-parse", c+"^1", c+"^2"), bTip+"\n"+rTip; got != want {
		t.Errorf("parents = %q, want %q", got, want)
	}
	if got := runGit(t, b, "log", "-1", "--format=%B", c); got != "Merge origin's board" {
		t.Errorf("message = %q", got)
	}
	if got := refOf(t, remote, boardRefName); got != c {
		t.Errorf("remote board = %q, want the merge %q", got, c)
	}
	if got := refOf(t, b, originTracking); got != c {
		t.Errorf("tracking = %q, want the merge %q", got, c)
	}
	wantReceived(t, syncOK(t, a), tb)
	if !testrepo.TaskStored(t, a, tb) {
		t.Errorf("A lacks %s", tb)
	}
}

func TestSyncMergeSameTask(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	shared := writeTask(t, a, "shared")
	syncOK(t, a)
	syncOK(t, b)
	editTask(t, a, shared, "edit in A")
	syncOK(t, a)
	editTask(t, b, shared, "edit in B")

	wantResult(t, syncOK(t, b), nil, nil, []string{shared})
	titles := titleOpsOf(t, b, shared)
	if !slices.Contains(titles, "edit in A") || !slices.Contains(titles, "edit in B") {
		t.Errorf("titles = %v, want both edits", titles)
	}
	path := "bugs/" + shared[:2] + "/" + shared
	head := runGit(t, b, "cat-file", "blob", boardRefName+":"+path+"/head")
	if parents := runGit(t, b, "cat-file", "blob", head+":parents"); len(strings.Fields(parents)) != 2 {
		t.Fatalf("head %s parents = %q, want a merge node", head, parents)
	}
	ops := runGit(t, b, "cat-file", "blob", head+":data/ops")
	if self := selfOf(t, b); !strings.Contains(ops, self) {
		t.Errorf("merge node ops = %s, want author %s", ops, self)
	}
	if got, want := refOf(t, remote, boardRefName), refOf(t, b, boardRefName); got != want {
		t.Errorf("remote board = %q, want %q", got, want)
	}
}

func TestSyncMergeUnrelatedChainsClassifies(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	ta := writeTask(t, a, "A")
	tb := writeTask(t, b, "B")
	syncOK(t, a)

	wantResult(t, syncOK(t, b), []string{ta}, []string{tb}, nil)
	wantReceived(t, syncOK(t, a), tb)
	for _, dir := range []string{a, b, remote} {
		for _, id := range []string{ta, tb} {
			if !testrepo.TaskStored(t, dir, id) {
				t.Errorf("%s lacks %s", dir, id)
			}
		}
	}
}

func TestSyncMergeNewIdentityEachSide(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	runGit(t, a, "config", "user.email", "a@example.com")
	runGit(t, b, "config", "user.email", "b@example.com")
	writeTask(t, a, "A")
	writeTask(t, b, "B")
	syncOK(t, a)
	syncOK(t, b)

	ids := runGit(t, b, "ls-tree", "--name-only", boardRefName+":identities/"+selfOf(t, a)[:2])
	if !strings.Contains(ids, selfOf(t, a)) {
		t.Errorf("B lacks A's identity %s", selfOf(t, a))
	}
	ids = runGit(t, b, "ls-tree", "--name-only", boardRefName+":identities/"+selfOf(t, b)[:2])
	if !strings.Contains(ids, selfOf(t, b)) {
		t.Errorf("B lacks its own identity %s", selfOf(t, b))
	}
}

func TestSyncMergeRemoteNeedsNewer(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "shared")
	syncOK(t, a)
	syncOK(t, b)
	ta := writeTask(t, a, "A")
	testrepo.MakeNewer(t, a, ta)
	runGit(t, a, "push", "origin", boardRefName+":"+boardRefName)
	writeTask(t, b, "B")
	bTip, rTip := refOf(t, b, boardRefName), refOf(t, remote, boardRefName)

	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	if !errors.Is(err, ErrRemoteNeedsNewer) {
		t.Fatalf("err = %v, want ErrRemoteNeedsNewer", err)
	}
	if got := refOf(t, b, boardRefName); got != bTip {
		t.Errorf("B's board moved to %s", got)
	}
	if got := refOf(t, remote, boardRefName); got != rTip {
		t.Errorf("the remote moved to %s", got)
	}
}

func TestSyncMergeRerunsWhenTheBoardMoves(t *testing.T) {
	t.Parallel()

	remote, _, b, _, ta, tb := divergedPair(t)
	var tc string
	hooks := syncHooks{merged: func() {
		if tc == "" {
			tc = writeTask(t, b, "C")
		}
	}}

	res := syncHooked(t, b, hooks)
	wantResult(t, res, []string{ta}, []string{tb, tc}, nil)
	for _, dir := range []string{b, remote} {
		if !testrepo.TaskStored(t, dir, tc) {
			t.Errorf("%s lacks %s", dir, tc)
		}
	}
	if got, want := refOf(t, remote, boardRefName), refOf(t, b, boardRefName); got != want {
		t.Errorf("remote board = %q, want %q", got, want)
	}
}

func TestSyncMergeThenPushLostMergesAgain(t *testing.T) {
	t.Parallel()

	remote, a, b, _, ta, tb := divergedPair(t)
	var td string
	hooks := syncHooks{merged: func() {
		if td == "" {
			td = writeTask(t, a, "D")
			syncOK(t, a)
		}
	}}

	res := syncHooked(t, b, hooks)
	wantResult(t, res, []string{ta, td}, []string{tb}, nil)
	for _, id := range []string{tb, td} {
		if !testrepo.TaskStored(t, remote, id) {
			t.Errorf("the remote lacks %s", id)
		}
	}
	if !testrepo.TaskStored(t, b, td) {
		t.Errorf("B lacks %s", td)
	}
	if got, want := refOf(t, remote, boardRefName), refOf(t, b, boardRefName); got != want {
		t.Errorf("remote board = %q, want %q", got, want)
	}
}

func TestSyncMergeKeepsUnknownTopLevel(t *testing.T) {
	t.Parallel()

	remote, a, b, _, _, _ := divergedPair(t)
	addTopLevel(t, a, map[string]string{"README": "r", "extra/x": "from A"})
	syncOK(t, a)
	addTopLevel(t, b, map[string]string{"extra/x": "from B"})
	bExtra := runGit(t, b, "rev-parse", boardRefName+":extra")

	res := syncOK(t, b)
	if got := runGit(t, b, "cat-file", "blob", boardRefName+":README"); got != "r" {
		t.Errorf("README = %q, want r", got)
	}
	if got := runGit(t, b, "rev-parse", boardRefName+":extra"); got != bExtra {
		t.Errorf("extra = %s, want B's %s", got, bExtra)
	}
	want := []string{"extra differs on origin's board; kept this one"}
	if !slices.Equal(res.Warnings, want) {
		t.Errorf("warnings = %q, want %q", res.Warnings, want)
	}
	if got, want := runGit(t, remote, "rev-parse", boardRefName+"^{tree}"),
		runGit(t, b, "rev-parse", boardRefName+"^{tree}"); got != want {
		t.Errorf("remote tree = %s, want B's %s", got, want)
	}
}

func TestSyncMergeNeedsUserEmail(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncOK(t, a)
	syncOK(t, b)
	addTopLevel(t, b, map[string]string{"extra": "e"})
	writeTask(t, a, "A2")
	syncOK(t, a)
	runGit(t, b, "config", "--unset", "user.email")
	bTip, rTip := refOf(t, b, boardRefName), refOf(t, remote, boardRefName)

	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	if err == nil || !strings.Contains(err.Error(), "user.email") {
		t.Fatalf("err = %v, want one about user.email", err)
	}
	if got := refOf(t, b, boardRefName); got != bTip {
		t.Errorf("B's board moved to %s", got)
	}
	if got := refOf(t, remote, boardRefName); got != rTip {
		t.Errorf("the remote moved to %s", got)
	}
}

func TestSyncMergeThenPushRefusedIsPartial(t *testing.T) {
	t.Parallel()

	remote, _, b, _, ta, _ := divergedPair(t)
	refuseAllPushes(t, remote)
	bTip, rTip := refOf(t, b, boardRefName), refOf(t, remote, boardRefName)

	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	var p *PartialSyncError
	if !errors.As(err, &p) {
		t.Fatalf("err = %v, want a PartialSyncError", err)
	}
	wantResult(t, p.Result, []string{ta}, nil, nil) // the push failed: nothing was sent
	c := refOf(t, b, boardRefName)
	if got, want := runGit(t, b, "rev-parse", c+"^1", c+"^2"), bTip+"\n"+rTip; got != want {
		t.Errorf("B's board parents = %q, want the merge of %q", got, want)
	}
	if got := refOf(t, remote, boardRefName); got != rTip {
		t.Errorf("the remote moved to %s", got)
	}
}

func TestSyncMergeInterrupted(t *testing.T) {
	t.Parallel()

	_, _, b, _, _, _ := divergedPair(t)
	bTip := refOf(t, b, boardRefName)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hooks := syncHooks{merged: cancel}

	_, err := Sync(b, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}, Context: ctx})
	if !errors.Is(err, ErrSyncInterrupted) {
		t.Fatalf("err = %v, want ErrSyncInterrupted", err)
	}
	var p *PartialSyncError
	if errors.As(err, &p) {
		t.Errorf("err is a PartialSyncError, but nothing landed")
	}
	if got := refOf(t, b, boardRefName); got != bTip {
		t.Errorf("B's board moved to %s", got)
	}
	if left := refsUnder(t, b, "refs/tasker/sync/"); left != "" {
		t.Errorf("scratch refs left: %q", left)
	}
}

func TestMergedRootUnion(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	blob := func(s string) repository.Hash {
		h, err := r.StoreData(ctx, []byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	tree := func(entries ...repository.TreeEntry) repository.Hash {
		h, err := r.StoreTree(ctx, entries)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	sub := func(name, content string) repository.TreeEntry {
		return repository.TreeEntry{ObjectType: repository.Tree, Name: name,
			Hash: tree(repository.TreeEntry{ObjectType: repository.Blob, Name: "x", Hash: blob(content)})}
	}
	file := func(name, content string) repository.TreeEntry {
		return repository.TreeEntry{ObjectType: repository.Blob, Name: name, Hash: blob(content)}
	}
	scratchBugs, scratchIDs := sub("bugs", "s1"), sub("identities", "s2")
	localA := file("a", "local")
	remoteB := file("b", "remote")
	scratch := tree(scratchBugs, scratchIDs)
	local := tree(sub("bugs", "l1"), sub("identities", "l2"), localA)
	remote := tree(sub("bugs", "r1"), sub("identities", "r2"), file("a", "remote"), remoteB)

	root, warnings, err := mergedRoot(ctx, r, scratch, local, remote, "origin")
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.ReadTree(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]repository.Hash{"bugs": scratchBugs.Hash, "identities": scratchIDs.Hash,
		"a": localA.Hash, "b": remoteB.Hash}
	if len(got) != len(want) {
		t.Errorf("root = %v, want %v", got, want)
	}
	for _, e := range got {
		if want[e.Name] != e.Hash {
			t.Errorf("%s = %s, want %s", e.Name, e.Hash, want[e.Name])
		}
	}
	if wantW := []string{"a differs on origin's board; kept this one"}; !slices.Equal(warnings, wantW) {
		t.Errorf("warnings = %q, want %q", warnings, wantW)
	}
}

// replaceAt is tree with the entry at path, a /-separated path, set to line,
// a git ls-tree line without its name, or removed when line is "". The
// path's folders must exist; a folder left empty is removed.
func replaceAt(t *testing.T, dir, tree, path, line string) string {
	t.Helper()
	first, rest, nested := strings.Cut(path, "/")
	var lines []string
	found := false
	for _, l := range strings.Split(runGit(t, dir, "ls-tree", tree), "\n") {
		meta, name, _ := strings.Cut(l, "\t")
		if l == "" || name != first {
			if l != "" {
				lines = append(lines, l)
			}
			continue
		}
		found = true
		next := line
		if nested {
			sub := replaceAt(t, dir, strings.Fields(meta)[2], rest, line)
			next = ""
			if runGit(t, dir, "ls-tree", sub) != "" {
				next = "040000 tree " + sub
			}
		}
		if next != "" {
			lines = append(lines, next+"\t"+first)
		}
	}
	if !found && !nested && line != "" {
		lines = append(lines, line+"\t"+first)
	}
	if len(lines) == 0 {
		return runGitIn(t, dir, "", "mktree")
	}
	return runGitIn(t, dir, strings.Join(lines, "\n")+"\n", "mktree")
}

// taskPath is the board path of task id's folder.
func taskPath(id string) string { return "bugs/" + id[:2] + "/" + id }

// rewriteBoard commits root onto dir's board and pushes the raw board to
// origin, forced.
func rewriteBoard(t *testing.T, dir, root string) {
	t.Helper()
	tip := refOf(t, dir, boardRefName)
	runGit(t, dir, "update-ref", boardRefName, commitOn(t, dir, root, tip), tip)
	runGit(t, dir, "push", "--force", "origin", boardRefName+":"+boardRefName)
}

// corruptTask rewrites the operations of task id's latest node on dir's
// board into a blob git-bug cannot read, and pushes the raw board.
func corruptTask(t *testing.T, dir, id string) {
	t.Helper()
	corruptEntity(t, dir, taskPath(id), "data/ops")
}

// corruptIdentity does the same to identity id's latest version.
func corruptIdentity(t *testing.T, dir, id string) {
	t.Helper()
	corruptEntity(t, dir, "identities/"+id[:2]+"/"+id, "data/version")
}

func corruptEntity(t *testing.T, dir, folder, blob string) {
	t.Helper()
	head := runGit(t, dir, "cat-file", "blob", boardRefName+":"+folder+"/head")
	bad := runGitIn(t, dir, "{", "hash-object", "-w", "--stdin")
	node := replaceAt(t, dir, head, blob, "100644 blob "+bad)
	headBlob := runGitIn(t, dir, node+"\n", "hash-object", "-w", "--stdin")
	root := refOf(t, dir, boardRefName+"^{tree}")
	root = replaceAt(t, dir, root, folder+"/nodes/"+node, "040000 tree "+node)
	root = replaceAt(t, dir, root, folder+"/nodes/"+head, "")
	root = replaceAt(t, dir, root, folder+"/head", "100644 blob "+headBlob)
	rewriteBoard(t, dir, root)
}

// dropTask removes task id from dir's board and pushes the raw board.
func dropTask(t *testing.T, dir, id string) {
	t.Helper()
	rewriteBoard(t, dir, replaceAt(t, dir, refOf(t, dir, boardRefName+"^{tree}"), taskPath(id), ""))
}

// wantMergeFailed checks that err is a MergeFailedError naming only bad as
// a task that could not be merged, and returns it.
func wantMergeFailed(t *testing.T, err error, bad string) *MergeFailedError {
	t.Helper()
	if !errors.Is(err, ErrMergeFailed) {
		t.Fatalf("err = %v, want ErrMergeFailed", err)
	}
	var m *MergeFailedError
	if !errors.As(err, &m) {
		t.Fatalf("err = %T, want a *MergeFailedError", err)
	}
	if len(m.Failed) != 1 || m.Failed[0].ID != bad || m.Failed[0].Namespace != "bugs" || m.Failed[0].Reason == "" {
		t.Fatalf("Failed = %+v, want one bugs entry for %s with a reason", m.Failed, bad)
	}
	if strings.HasPrefix(m.Failed[0].Reason, "tasker:") {
		t.Errorf("Reason = %q, want git-bug's text", m.Failed[0].Reason)
	}
	if got, want := m.Error(), "tasker: 1 task from origin could not be merged, so nothing was sent"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if m.Remote != "origin" {
		t.Errorf("Remote = %q, want origin", m.Remote)
	}
	return m
}

// failedMerge sets up the merge of TestSyncMergeFailurePushesNothing: A
// sends ta and a task tbad git-bug cannot read, B writes tb, and B syncs.
func failedMerge(t *testing.T) (remote, a, b, ta, tbad, tb string) {
	t.Helper()
	remote = newRemote(t)
	a, b = newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "shared")
	syncOK(t, a)
	syncOK(t, b)
	ta = writeTask(t, a, "A")
	tbad = writeTask(t, a, "bad")
	corruptTask(t, a, tbad)
	tb = writeTask(t, b, "B")
	bTip, rTip := refOf(t, b, boardRefName), refOf(t, remote, boardRefName)

	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	m := wantMergeFailed(t, err, tbad)
	var p *PartialSyncError
	if errors.As(err, &p) {
		t.Errorf("err is a PartialSyncError")
	}
	wantResult(t, m.Merged, []string{ta}, nil, nil)
	if got := refOf(t, remote, boardRefName); got != rTip {
		t.Errorf("the remote moved to %s", got)
	}
	c := refOf(t, b, boardRefName)
	if got := runGit(t, b, "rev-list", "--parents", "-1", c); got != c+" "+bTip {
		t.Errorf("B's board commit and parents = %q, want one parent %s", got, bTip)
	}
	if got := runGit(t, b, "log", "-1", "--format=%B", c); got != "Merge origin's board (partial)" {
		t.Errorf("message = %q", got)
	}
	if !testrepo.TaskStored(t, b, ta) {
		t.Errorf("B lacks %s", ta)
	}
	if testrepo.TaskStored(t, b, tbad) {
		t.Errorf("B holds %s", tbad)
	}
	if got := refOf(t, b, originTracking); got != rTip {
		t.Errorf("tracking = %q, want the remote tip %q", got, rTip)
	}
	if left := refsUnder(t, b, "refs/tasker/sync/"); left != "" {
		t.Errorf("scratch refs left: %q", left)
	}
	return remote, a, b, ta, tbad, tb
}

func TestSyncMergeFailurePushesNothing(t *testing.T) {
	t.Parallel()

	failedMerge(t)
}

func TestSyncMergeFailureThenFixedMerges(t *testing.T) {
	t.Parallel()

	remote, a, b, ta, tbad, tb := failedMerge(t)
	dropTask(t, a, tbad)

	wantSent(t, syncOK(t, b), tb)
	for _, id := range []string{ta, tb} {
		if !testrepo.TaskStored(t, remote, id) {
			t.Errorf("the remote lacks %s", id)
		}
	}
	if testrepo.TaskStored(t, remote, tbad) {
		t.Errorf("the remote holds %s", tbad)
	}
	c := refOf(t, b, boardRefName)
	if got := refOf(t, remote, boardRefName); got != c {
		t.Errorf("remote board = %q, want B's merge %q", got, c)
	}
	if got := len(strings.Fields(runGit(t, b, "rev-list", "--parents", "-1", c))); got != 3 {
		t.Errorf("B's board commit has %d parents, want 2", got-1)
	}
}

func TestSyncMergeWhereNothingMergedKeepsTheWarnings(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "shared")
	syncOK(t, a)
	syncOK(t, b)
	tbad := writeTask(t, a, "bad")
	addTopLevel(t, a, map[string]string{"extra/x": "from A"})
	corruptTask(t, a, tbad)
	writeTask(t, b, "B")
	addTopLevel(t, b, map[string]string{"extra/x": "from B"})
	bTip := refOf(t, b, boardRefName)

	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	m := wantMergeFailed(t, err, tbad)
	if got := refOf(t, b, boardRefName); got != bTip {
		t.Errorf("B's board moved to %s", got)
	}
	want := []string{"extra differs on origin's board; kept this one"}
	if !slices.Equal(m.Merged.Warnings, want) {
		t.Errorf("warnings = %q, want %q", m.Merged.Warnings, want)
	}
}

func TestSyncMergeWhereNoTaskMergedLandsTheRemotesTopLevel(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "shared")
	syncOK(t, a)
	syncOK(t, b)
	tbad := writeTask(t, a, "bad")
	addTopLevel(t, a, map[string]string{"extra/y": "from A"})
	corruptTask(t, a, tbad)
	writeTask(t, b, "B")
	bTip := refOf(t, b, boardRefName)

	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	wantMergeFailed(t, err, tbad)
	c := refOf(t, b, boardRefName)
	if got := runGit(t, b, "rev-list", "--parents", "-1", c); got != c+" "+bTip {
		t.Errorf("B's board commit and parents = %q, want one parent %s", got, bTip)
	}
	if got, want := runGit(t, b, "rev-parse", boardRefName+":extra"), runGit(t, a, "rev-parse", boardRefName+":extra"); got != want {
		t.Errorf("extra = %s, want A's %s", got, want)
	}

	_, err = Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	wantMergeFailed(t, err, tbad)
	if got := refOf(t, b, boardRefName); got != c {
		t.Errorf("the second sync moved B's board to %s", got)
	}
}

func TestSyncMergeFailureIsNotPartial(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "shared")
	syncOK(t, a)
	syncOK(t, b)
	tb := writeTask(t, b, "B")
	var tbad, rTip, bTip string
	hooks := syncHooks{pushed: sync.OnceFunc(func() {
		// B's push landed. A takes it and sends a task git-bug cannot read,
		// B writes another task, and B's tracking update loses, so the next
		// round merges.
		syncOK(t, a)
		tbad = writeTask(t, a, "bad")
		corruptTask(t, a, tbad)
		pushed := refOf(t, b, boardRefName)
		writeTask(t, b, "C")
		runGit(t, b, "update-ref", originTracking, pushed)
		rTip, bTip = refOf(t, remote, boardRefName), refOf(t, b, boardRefName)
	})}

	_, err := Sync(b, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}})
	var p *PartialSyncError
	if errors.As(err, &p) {
		t.Fatalf("err is a PartialSyncError: %v", err)
	}
	m := wantMergeFailed(t, err, tbad)
	wantSent(t, m.Merged, tb)
	if got := refOf(t, remote, boardRefName); got != rTip {
		t.Errorf("the remote moved to %s", got)
	}
	// Nothing merged in the failed round, so B's board did not move.
	if got := refOf(t, b, boardRefName); got != bTip {
		t.Errorf("B's board moved to %s", got)
	}
}

func TestSyncMergeCallsAfterMergeBeforePush(t *testing.T) {
	t.Parallel()

	remote, _, b, _, ta, tb := divergedPair(t)
	rTip := refOf(t, remote, boardRefName)
	var calls int
	var boardAt, remoteAt, th string
	res, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}, AfterMerge: func() error {
		calls++
		boardAt, remoteAt = refOf(t, b, boardRefName), refOf(t, remote, boardRefName)
		th = writeTask(t, b, "healed")
		return nil
	}})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if calls != 1 {
		t.Fatalf("AfterMerge called %d times, want 1", calls)
	}
	if got := runGit(t, b, "rev-list", "--parents", "-n1", boardAt); len(strings.Fields(got)) != 3 {
		t.Errorf("board at AfterMerge = %q, want the merge commit", got)
	}
	if remoteAt != rTip {
		t.Errorf("remote at AfterMerge = %s, want the old tip %s", remoteAt, rTip)
	}
	if !testrepo.TaskStored(t, remote, th) {
		t.Errorf("remote lacks %s, written by AfterMerge", th)
	}
	if got, want := refOf(t, remote, boardRefName), refOf(t, b, boardRefName); got != want {
		t.Errorf("remote board = %s, want the healed board %s", got, want)
	}
	wantResult(t, res, []string{ta}, []string{tb, th}, nil)
}

func TestSyncMergeDoesNotCallAfterMergeWithoutAMerge(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	never := func() error { t.Error("AfterMerge called"); return nil }
	for _, dir := range []string{a, b, a} { // push, fast-forward, up to date
		if _, err := Sync(dir, SyncOptions{Stderr: &bytes.Buffer{}, AfterMerge: never}); err != nil {
			t.Fatalf("Sync(%s): %v", dir, err)
		}
	}
	_, _, b2, _, _, _ := failedMerge(t)
	if _, err := Sync(b2, SyncOptions{Stderr: &bytes.Buffer{}, AfterMerge: never}); !errors.Is(err, ErrMergeFailed) {
		t.Fatalf("Sync = %v, want ErrMergeFailed", err)
	}
}

func TestSyncMergeAfterMergeErrorWarns(t *testing.T) {
	t.Parallel()

	remote, _, b, _, ta, tb := divergedPair(t)
	res, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}, AfterMerge: func() error { return errors.New("boom") }})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if got, want := refOf(t, remote, boardRefName), refOf(t, b, boardRefName); got != want {
		t.Errorf("remote board = %s, want the merge %s", got, want)
	}
	if !slices.Contains(res.Warnings, "could not heal the merged board: boom") {
		t.Errorf("Warnings = %q, want the heal failure", res.Warnings)
	}
	wantResult(t, res, []string{ta}, []string{tb}, nil)
}

// The summary counts each kind with its own noun and the singular for one.
func TestMergeFailedSummary(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		failed []MergeFailure
		want   string
	}{
		{[]MergeFailure{{ID: "a", Namespace: "bugs"}, {ID: "b", Namespace: "bugs"}}, "2 tasks from origin could not be merged"},
		{[]MergeFailure{{ID: "i", Namespace: "identities"}}, "1 identity from origin could not be merged"},
		{[]MergeFailure{{ID: "a", Namespace: "bugs"}, {ID: "i", Namespace: "identities"}, {ID: "j", Namespace: "identities"}}, "1 task and 2 identities from origin could not be merged"},
		{[]MergeFailure{{ID: "a", Namespace: "bugs"}, {Namespace: "bugs"}}, "1 task from origin could not be merged and the merge itself failed"},
		{[]MergeFailure{{Namespace: "bugs"}}, "the merge from origin failed"},
	} {
		e := &MergeFailedError{Remote: "origin", Failed: c.failed}
		if got := e.Summary(); got != c.want {
			t.Errorf("Summary(%v) = %q, want %q", c.failed, got, c.want)
		}
	}
}

// A Ctrl+C that arrives once the partial merge has landed must not cost the
// failed list: the landed merge is still classified, and the error is the
// MergeFailedError, joined with the interrupt.
// Serial: a hold is the process's, and another test's would count here.
func TestSyncInterruptAfterPartialLandsKeepsFailedList(t *testing.T) {
	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "shared")
	syncOK(t, a)
	syncOK(t, b)
	writeTask(t, a, "A")
	tbad := writeTask(t, a, "bad")
	corruptTask(t, a, tbad)
	writeTask(t, b, "B")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	held := false
	hooks := syncHooks{partial: func() { held = interrupt.Held(); cancel() }}
	_, err := Sync(b, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}, Context: ctx})
	m := wantMergeFailed(t, err, tbad)
	if !m.Merged.Landed {
		t.Errorf("Merged = %+v, want Landed", m.Merged)
	}
	if !errors.Is(err, ErrSyncInterrupted) {
		t.Errorf("err = %v, want it joined with ErrSyncInterrupted", err)
	}
	if !held {
		t.Error("nothing held an interrupt off between the move and its classification")
	}
}

// A board that moves under a partial merge makes the round run again, and
// both the change and what merged are kept.
func TestSyncPartialMergeRerunsWhenTheBoardMoves(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "shared")
	syncOK(t, a)
	syncOK(t, b)
	ta := writeTask(t, a, "A")
	tbad := writeTask(t, a, "bad")
	corruptTask(t, a, tbad)
	tb := writeTask(t, b, "B")
	rTip := refOf(t, remote, boardRefName)
	var tc string
	merges := 0
	hooks := syncHooks{merged: func() {
		if merges++; merges == 1 {
			tc = writeTask(t, b, "C")
		}
	}}

	_, err := Sync(b, SyncOptions{hooks: hooks, Stderr: &bytes.Buffer{}})
	m := wantMergeFailed(t, err, tbad)
	wantResult(t, m.Merged, []string{ta}, nil, nil)
	if merges != 2 {
		t.Errorf("merged %d times, want 2", merges)
	}
	for _, id := range []string{ta, tb, tc} {
		if !testrepo.TaskStored(t, b, id) {
			t.Errorf("B lacks %s", id)
		}
	}
	if got := refOf(t, remote, boardRefName); got != rTip {
		t.Errorf("the remote moved to %s", got)
	}
}

// An identity that cannot be merged is named, and so is every task that needs
// it; the rest of the board merges.
func TestSyncMergeFailingIdentity(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	runGit(t, a, "config", "user.email", "a@example.com")
	runGit(t, b, "config", "user.email", "b@example.com")
	writeTask(t, b, "shared")
	syncOK(t, b)
	syncOK(t, a)
	ta := writeTask(t, a, "A")
	author := selfOf(t, a)
	corruptIdentity(t, a, author)
	tb := writeTask(t, b, "B")
	rTip := refOf(t, remote, boardRefName)

	_, err := Sync(b, SyncOptions{Stderr: &bytes.Buffer{}})
	var m *MergeFailedError
	if !errors.As(err, &m) {
		t.Fatalf("err = %v, want a *MergeFailedError", err)
	}
	var failed []string
	for _, f := range m.Failed {
		if f.Reason == "" {
			t.Errorf("%s %s failed without a reason", f.Namespace, f.ID)
		}
		failed = append(failed, f.Namespace+" "+f.ID)
	}
	if want := []string{"bugs " + ta, "identities " + author}; !slices.Equal(failed, want) {
		t.Errorf("Failed = %q, want %q", failed, want)
	}
	if want := "tasker: 1 task and 1 identity from origin could not be merged, so nothing was sent"; m.Error() != want {
		t.Errorf("Error() = %q, want %q", m.Error(), want)
	}
	if testrepo.TaskStored(t, b, ta) || !testrepo.TaskStored(t, b, tb) {
		t.Error("B should hold its own task and not the one whose author failed")
	}
	if got := refOf(t, remote, boardRefName); got != rTip {
		t.Errorf("the remote moved to %s", got)
	}
}
