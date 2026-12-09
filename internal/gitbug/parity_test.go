package gitbug

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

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
	err := checkParity(context.Background(), old, staged, nodes, tracking)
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
	trackingRoot, err := convert(ctx, git, heads, nodes)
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
		diffs = append(diffs, "bugs 000000"+string(rune('0'+i))+": missing")
	}
	got := (&ParityError{Diffs: diffs}).Error()
	if !strings.HasPrefix(got, ErrParity.Error()) {
		t.Errorf("%q does not start with %q", got, ErrParity.Error())
	}
	if !strings.Contains(got, diffs[4]) || strings.Contains(got, diffs[5]) || !strings.HasSuffix(got, "and 2 more") {
		t.Errorf("Error() = %q, want the first five diffs and \"and 2 more\"", got)
	}
}
