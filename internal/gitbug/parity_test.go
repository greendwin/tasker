package gitbug

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/testrepo"
)

// parityRepo is an old-storage repository with two tasks, the first with a
// label and a comment, and the identity that wrote them.
func parityRepo(t *testing.T) (dir string, ids []string) {
	t.Helper()
	dir = newOldRepo(t)
	withRepo(t, dir, func(r *Repo) {
		for _, title := range []string{"One", "Two"} {
			id, err := r.Create(title, "body of "+title, nil)
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		if err := r.SetLabels(ids[0], []string{"t:status:wip"}, nil); err != nil {
			t.Fatal(err)
		}
		comment(t, r, ids[0], "a note")
	})
	return dir, ids
}

// openOld opens dir's old storage, closed when the test ends.
func openOld(t *testing.T, dir string) *Repo {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

// parityDiffs runs checkParity and returns its diffs, nil when it passes.
func parityDiffs(t *testing.T, old, staged *Repo, nodes map[repository.Hash]repository.Hash, tracking map[string]trackingPair) []string {
	t.Helper()
	err := checkParity(context.Background(), old, staged, nodes, nil, tracking)
	if err == nil {
		return nil
	}
	var pe *ParityError
	if !errors.As(err, &pe) || !errors.Is(err, ErrParity) {
		t.Fatalf("checkParity: %v, want a ParityError", err)
	}
	return pe.Diffs
}

func TestParityMatchesAConversion(t *testing.T) {
	dir, _ := parityRepo(t)
	root, nodes, err := convertLocal(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	staged := stageBoard(t, dir, root)
	if diffs := parityDiffs(t, openOld(t, dir), staged, nodes, nil); diffs != nil {
		t.Errorf("diffs on a faithful conversion: %v", diffs)
	}
}

func TestParityCatchesADroppedOperation(t *testing.T) {
	dir, ids := parityRepo(t)
	root, nodes, err := convertLocal(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	// The broken conversion: the task's head is its head's parent, so the
	// last operation is gone.
	ctx := context.Background()
	git := oldGit(t, dir)
	head, err := boardHead(ctx, git, "staged", root, bugsNamespace, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	n, ok, err := readNode(ctx, git, head)
	if err != nil || !ok || len(n.Parents) != 1 {
		t.Fatalf("head node %s: %+v, ok %v, err %v", head, n, ok, err)
	}
	if root, err = boardWithHead(ctx, git, root, bugsNamespace, ids[0], n.Parents[0]); err != nil {
		t.Fatal(err)
	}

	staged := stageBoard(t, dir, root)
	diffs := parityDiffs(t, openOld(t, dir), staged, nodes, nil)
	if want := "bugs " + ids[0][:7] + ": operations"; !slices.Contains(diffs, want) {
		t.Errorf("diffs %v, want %q among them", diffs, want)
	}
	for _, d := range diffs {
		if strings.Contains(d, ids[1][:7]) {
			t.Errorf("diff %q names the untouched task", d)
		}
	}
}

func TestParityCatchesAMissingEntity(t *testing.T) {
	dir, ids := parityRepo(t)
	root, nodes, err := convertLocal(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	root, changed, err := boardWithout(context.Background(), oldGit(t, dir), root, bugsNamespace, ids[1])
	if err != nil || !changed {
		t.Fatalf("boardWithout: changed %v, err %v", changed, err)
	}

	staged := stageBoard(t, dir, root)
	diffs := parityDiffs(t, openOld(t, dir), staged, nodes, nil)
	if want := []string{"bugs " + ids[1][:7] + ": missing"}; !slices.Equal(diffs, want) {
		t.Errorf("diffs %v, want %v", diffs, want)
	}
}

func TestParityKeepsUnreadable(t *testing.T) {
	dir, ids := parityRepo(t)
	// Damage writes to the board when the suite runs on it; dir is on the
	// old storage whatever the suite runs on.
	t.Setenv("TASKER_TEST_STORAGE", "")
	testrepo.Damage(t, dir, ids[0])
	old := openOld(t, dir)
	if _, unreadable, err := old.Snapshots(); err != nil || len(unreadable) != 1 {
		t.Fatalf("old Snapshots: unreadable %v, err %v; want the damaged task", unreadable, err)
	}

	root, nodes, err := convertLocal(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	staged := stageBoard(t, dir, root)
	if diffs := parityDiffs(t, old, staged, nodes, nil); diffs != nil {
		t.Errorf("diffs with a damaged task carried over: %v", diffs)
	}
}

func TestParityChecksTrackingBoards(t *testing.T) {
	dir, ids := parityRepo(t)
	runGit(t, dir, "fetch", "--quiet", dir,
		"refs/bugs/*:refs/remotes/origin/bugs/*", "refs/identities/*:refs/remotes/origin/identities/*")
	ctx := context.Background()
	git := oldGit(t, dir)
	root, nodes, err := convertLocal(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	heads, err := oldHeadsOf(ctx, git, "remotes/origin/")
	if err != nil {
		t.Fatal(err)
	}
	trackingRoot, err := convert(ctx, git, filepath.Join(dir, ".git"), heads, nodes)
	if err != nil {
		t.Fatal(err)
	}
	staged := stageBoard(t, dir, root)
	old := openOld(t, dir)

	pair := trackingPair{heads: heads, root: trackingRoot, nodes: nodes}
	if diffs := parityDiffs(t, old, staged, nodes, map[string]trackingPair{"origin": pair}); diffs != nil {
		t.Errorf("diffs on a faithful tracking board: %v", diffs)
	}

	pair.root, _, err = boardWithout(ctx, git, trackingRoot, bugsNamespace, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if pair.root, err = boardWithHead(ctx, git, pair.root, bugsNamespace, ids[1], nodes[heads[bugsNamespace][ids[0]]]); err != nil {
		t.Fatal(err)
	}
	diffs := parityDiffs(t, old, staged, nodes, map[string]trackingPair{"origin": pair})
	want := []string{
		"remotes/origin/bugs " + ids[0][:7] + ": missing",
		"remotes/origin/bugs " + ids[1][:7] + ": head",
	}
	slices.Sort(want) // diffs come by id
	if !slices.Equal(diffs, want) {
		t.Errorf("diffs %v, want %v", diffs, want)
	}
}

func TestParityErrorListsTheFirstFive(t *testing.T) {
	var diffs []string
	for i := range 7 {
		diffs = append(diffs, fmt.Sprintf("bugs %07d: missing", i))
	}
	got := (&ParityError{Diffs: diffs}).Error()
	if !strings.HasPrefix(got, ErrParity.Error()) {
		t.Errorf("%q does not start with %q", got, ErrParity.Error())
	}
	if !strings.Contains(got, diffs[4]) || strings.Contains(got, diffs[5]) || !strings.HasSuffix(got, "and 2 more") {
		t.Errorf("Error() = %q, want the first five diffs and \"and 2 more\"", got)
	}
}

// fetchTracking copies dir's own old refs into refs/remotes/<remote>/.
func fetchTracking(t *testing.T, dir, remote string) {
	t.Helper()
	runGit(t, dir, "fetch", "--quiet", dir,
		"refs/bugs/*:refs/remotes/"+remote+"/bugs/*",
		"refs/identities/*:refs/remotes/"+remote+"/identities/*")
}

// convertTracking converts remote's tracking refs in dir, sharing nodes.
func convertTracking(t *testing.T, dir, remote string, nodes map[repository.Hash]repository.Hash) trackingPair {
	t.Helper()
	ctx := context.Background()
	git := oldGit(t, dir)
	heads, err := oldHeadsOf(ctx, git, "remotes/"+remote+"/")
	if err != nil {
		t.Fatal(err)
	}
	root, err := convert(ctx, git, filepath.Join(dir, ".git"), heads, nodes)
	if err != nil {
		t.Fatal(err)
	}
	return trackingPair{heads: heads, root: root, nodes: nodes}
}

func TestParityCatchesAnOmittedRemote(t *testing.T) {
	dir, _ := parityRepo(t)
	fetchTracking(t, dir, "origin")
	fetchTracking(t, dir, "backup")
	root, nodes, err := convertLocal(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	origin := convertTracking(t, dir, "origin", nodes)
	staged := stageBoard(t, dir, root)

	diffs := parityDiffs(t, openOld(t, dir), staged, nodes, map[string]trackingPair{"origin": origin})
	if want := []string{"remotes backup: missing"}; !slices.Equal(diffs, want) {
		t.Errorf("diffs %v, want %v", diffs, want)
	}
}

func TestParityReadsTrackingRefsAfresh(t *testing.T) {
	dir, ids := parityRepo(t)
	fetchTracking(t, dir, "origin")
	root, nodes, err := convertLocal(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	origin := convertTracking(t, dir, "origin", nodes)
	staged := stageBoard(t, dir, root)
	// The remote's ref goes after the conversion read it.
	runGit(t, dir, "update-ref", "-d", "refs/remotes/origin/bugs/"+ids[1])

	diffs := parityDiffs(t, openOld(t, dir), staged, nodes, map[string]trackingPair{"origin": origin})
	if want := []string{"remotes/origin/bugs " + ids[1][:7] + ": extra"}; !slices.Equal(diffs, want) {
		t.Errorf("diffs %v, want %v", diffs, want)
	}
}

func TestParityCatchesAnIdentityAtAnOlderVersion(t *testing.T) {
	dir, _ := parityRepo(t)
	var who string
	withRepo(t, dir, func(r *Repo) {
		ctx := context.Background()
		me, err := r.cache.GetUserIdentity(ctx)
		if err != nil {
			t.Fatal(err)
		}
		who = me.Id().String()
		if err := me.Mutate(r.git, func(m *identity.Mutator) { m.Name = "Renamed User" }); err != nil {
			t.Fatal(err)
		}
		if err := me.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	})
	root, nodes, err := convertLocal(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	git := oldGit(t, dir)
	head, err := boardHead(ctx, git, "staged", root, "identities", who)
	if err != nil {
		t.Fatal(err)
	}
	n, ok, err := readNode(ctx, git, head)
	if err != nil || !ok || len(n.Parents) != 1 {
		t.Fatalf("identity head node %s: %+v, ok %v, err %v", head, n, ok, err)
	}
	if root, err = boardWithHead(ctx, git, root, "identities", who, n.Parents[0]); err != nil {
		t.Fatal(err)
	}

	staged := stageBoard(t, dir, root)
	diffs := parityDiffs(t, openOld(t, dir), staged, nodes, nil)
	for _, field := range []string{"head", "name"} {
		if want := "identities " + who[:7] + ": " + field; !slices.Contains(diffs, want) {
			t.Errorf("diffs %v, want %q among them", diffs, want)
		}
	}
}

func TestParityCatchesATaskNewerOnTheBoard(t *testing.T) {
	dir, ids := parityRepo(t)
	root, nodes, err := convertLocal(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	// The task's head on the board becomes a node a newer tasker wrote,
	// with the converted head as its parent.
	ctx := context.Background()
	git := oldGit(t, dir)
	head, err := boardHead(ctx, git, "staged", root, bugsNamespace, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	n, _, err := readNode(ctx, git, head)
	if err != nil {
		t.Fatal(err)
	}
	marker, err := git.StoreData(ctx, []byte("2\n"))
	if err != nil {
		t.Fatal(err)
	}
	parents, err := git.StoreData(ctx, []byte(string(head)+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	newer, err := git.StoreTree(ctx, []repository.TreeEntry{
		{ObjectType: repository.Blob, Hash: marker, Name: nodeMarker},
		{ObjectType: repository.Tree, Hash: n.Data, Name: nodeDataName},
		{ObjectType: repository.Blob, Hash: parents, Name: nodeParents},
	})
	if err != nil {
		t.Fatal(err)
	}
	headBlob, err := git.StoreData(ctx, []byte(string(newer)+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := entityPath(bugsNamespace, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	root, err = editTree(ctx, git, root, strings.Split(p, "/"), func(entries []repository.TreeEntry) ([]repository.TreeEntry, error) {
		return setEntry(entries, repository.TreeEntry{ObjectType: repository.Blob, Hash: headBlob, Name: boardHeadName}), nil
	})
	if err != nil {
		t.Fatal(err)
	}

	staged := stageBoard(t, dir, root)
	if _, unreadable, err := staged.Snapshots(); err != nil || len(unreadable) != 1 || !unreadable[0].Newer {
		t.Fatalf("staged Snapshots: unreadable %v, err %v; want the task newer", unreadable, err)
	}
	diffs := parityDiffs(t, openOld(t, dir), staged, nodes, nil)
	if want := "bugs " + ids[0][:7] + ": readable"; !slices.Contains(diffs, want) {
		t.Errorf("diffs %v, want %q among them", diffs, want)
	}
}

func TestParityRefusesTheOldStorageAsStaged(t *testing.T) {
	dir, _ := parityRepo(t)
	old := openOld(t, dir)
	err := checkParity(context.Background(), old, old, nil, nil, nil)
	if err == nil || errors.Is(err, ErrParity) || !strings.HasPrefix(err.Error(), "tasker: ") {
		t.Errorf("checkParity on the old storage twice: %v, want a tasker: error", err)
	}
}
