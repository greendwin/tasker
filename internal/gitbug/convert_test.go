package gitbug

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/greendwin/tasker/internal/testrepo"
)

// newOldRepo is a repository on the old storage, whatever TASKER_TEST_STORAGE says.
func newOldRepo(t *testing.T) string {
	t.Helper()
	dir := testrepo.New(t)
	cmd := exec.Command("git", "config", "--unset-all", "tasker.storage")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		// 5: the key was not set.
		if !errors.As(err, &exit) || exit.ExitCode() != 5 {
			t.Fatalf("git config --unset-all tasker.storage: %v\n%s", err, out)
		}
	}
	return dir
}

// oldGit opens the git objects and refs of dir, closed when the test ends.
func oldGit(t *testing.T, dir string) *repository.GoGitRepo {
	t.Helper()
	repo, err := repository.OpenDefault(filepath.Join(dir, ".git"), oldNamespace)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	return repo.(*repository.ComposedRepo).RepoData.(*repository.GoGitRepo)
}

// convertLocal converts dir's local old refs with a fresh node map.
func convertLocal(t *testing.T, dir string) (repository.Hash, map[repository.Hash]repository.Hash, error) {
	t.Helper()
	ctx := context.Background()
	git := oldGit(t, dir)
	heads, err := oldHeadsOf(ctx, git, "")
	if err != nil {
		t.Fatal(err)
	}
	nodes := map[repository.Hash]repository.Hash{}
	root, err := convert(ctx, git, heads, nodes)
	return root, nodes, err
}

// stageBoard commits root on refs/tasker/test, as the only commit there, and
// opens the board it holds with the cache namespace tasker-test, closed when
// the test ends.
func stageBoard(t *testing.T, dir string, root repository.Hash) *Repo {
	t.Helper()
	ctx := context.Background()
	ref := openBoardRefAt(oldGit(t, dir), filepath.Join(dir, ".git"), dir, "tasker", "test")
	prev, _, err := ref.tip(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h, err := ref.commit(ctx, root, "", "converted\n", testWho)
	if err != nil {
		t.Fatal(err)
	}
	if err := ref.move(ctx, prev, h); err != nil {
		t.Fatal(err)
	}
	at := func(git *repository.GoGitRepo, gitDir, configDir string) *boardRef {
		return openBoardRefAt(git, gitDir, configDir, "tasker", "test")
	}
	board, err := openBoard(dir, at, "tasker-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = board.Close() })
	return board
}

func comment(t *testing.T, r *Repo, id, text string) {
	t.Helper()
	ctx := context.Background()
	cached, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := cached.AddComment(ctx, text); err != nil {
		t.Fatal(err)
	}
	if err := cached.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestConvertIsDeterministic(t *testing.T) {
	a := newOldRepo(t)
	withRepo(t, a, func(r *Repo) {
		for _, title := range []string{"One", "Two"} {
			id, err := r.Create(title, "body", nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.SetLabels(id, []string{"t:status:wip"}, nil); err != nil {
				t.Fatal(err)
			}
			comment(t, r, id, "a note on "+title)
		}
	})
	b := newOldRepo(t)
	runGit(t, b, "fetch", "--quiet", a, "refs/bugs/*:refs/bugs/*", "refs/identities/*:refs/identities/*")

	rootA, _, err := convertLocal(t, a)
	if err != nil {
		t.Fatal(err)
	}
	rootB, _, err := convertLocal(t, b)
	if err != nil {
		t.Fatal(err)
	}
	if rootA == "" || rootA != rootB {
		t.Fatalf("root in A = %q, in B = %q; want the same tree", rootA, rootB)
	}
}

func TestConvertMergeHistoryParentsFirst(t *testing.T) {
	a := newOldRepo(t)
	var id string
	withRepo(t, a, func(r *Repo) {
		var err error
		if id, err = r.Create("Shared", "", nil); err != nil {
			t.Fatal(err)
		}
	})
	b := newOldRepo(t)
	runGit(t, b, "fetch", "--quiet", a, "refs/bugs/*:refs/bugs/*", "refs/identities/*:refs/identities/*")
	withRepo(t, a, func(r *Repo) {
		if err := r.SetTitle(id, "Renamed in A"); err != nil {
			t.Fatal(err)
		}
	})
	withRepo(t, b, func(r *Repo) {
		if err := r.SetLabels(id, []string{"from-b"}, nil); err != nil {
			t.Fatal(err)
		}
	})
	runGit(t, b, "fetch", "--quiet", a,
		"refs/bugs/*:refs/remotes/origin/bugs/*", "refs/identities/*:refs/remotes/origin/identities/*")

	var want []any
	withRepo(t, b, func(r *Repo) {
		for res := range r.cache.MergeAll(context.Background(), "origin") {
			if res.Err != nil || res.Status == entity.MergeStatusInvalid {
				t.Fatalf("merge %s: %v %s", res.Id, res.Err, res.Reason)
			}
		}
		snaps, unreadable, err := r.Snapshots()
		if err != nil || len(unreadable) > 0 {
			t.Fatalf("Snapshots: %v, unreadable %v", err, unreadable)
		}
		if len(snaps) != 1 || snaps[0].Title != "Renamed in A" || !slices.Contains(snaps[0].Labels, "from-b") {
			t.Fatalf("the merged task is %+v, want both edits", snaps)
		}
		for _, s := range snaps {
			want = append(want, s)
		}
	})
	if parents := strings.Fields(runGit(t, b, "rev-list", "--parents", "-n1", "refs/bugs/"+id)); len(parents) != 3 {
		t.Fatalf("refs/bugs/%s is not a merge: %v", id, parents)
	}
	commits, err := strconv.Atoi(runGit(t, b, "rev-list", "--count", "refs/bugs/"+id))
	if err != nil {
		t.Fatal(err)
	}

	root, _, err := convertLocal(t, b)
	if err != nil {
		t.Fatal(err)
	}
	board := stageBoard(t, b, root)
	nodes := runGit(t, b, "ls-tree", "--name-only", "refs/tasker/test:bugs/"+id[:2]+"/"+id+"/nodes")
	if got := len(strings.Fields(nodes)); got != commits {
		t.Errorf("%d nodes, want %d, one per commit", got, commits)
	}

	snaps, unreadable, err := board.Snapshots()
	if err != nil || len(unreadable) > 0 {
		t.Fatalf("board Snapshots: %v, unreadable %v", err, unreadable)
	}
	var got []any
	for _, s := range snaps {
		got = append(got, s)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("board snapshots\n%+v\nwant the old ones\n%+v", got, want)
	}
}

func TestConvertRefusesSignedHistory(t *testing.T) {
	dir := newOldRepo(t)
	id := createTask(t, dir, "Signed")
	ctx := context.Background()
	git := oldGit(t, dir)
	head, err := git.ResolveRef(ctx, "bugs", id)
	if err != nil {
		t.Fatal(err)
	}
	real, err := git.ReadCommit(ctx, head)
	if err != nil {
		t.Fatal(err)
	}
	sig := object.Signature{Name: "Test User", Email: "test@example.com", When: time.Unix(1700000000, 0).UTC()}
	c := object.Commit{
		Author:       sig,
		Committer:    sig,
		Message:      "signed\n",
		TreeHash:     plumbing.NewHash(real.TreeHash.String()),
		ParentHashes: []plumbing.Hash{plumbing.NewHash(head.String())},
		// git-bug reads a commit's signature as PGP armor and fails on
		// anything else, so the stand-in signature is armored.
		PGPSignature: "-----BEGIN PGP SIGNATURE-----\n\neA==\n-----END PGP SIGNATURE-----\n",
	}
	obj := &plumbing.MemoryObject{}
	if err := c.Encode(obj); err != nil {
		t.Fatal(err)
	}
	ref := openBoardRefAt(git, filepath.Join(dir, ".git"), dir, "tasker", "test")
	signed, err := ref.objects.SetEncodedObject(obj)
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "update-ref", "refs/bugs/"+id, signed.String())

	_, nodes, err := convertLocal(t, dir)
	var refused *SignedError
	if !errors.As(err, &refused) || !errors.Is(err, ErrSignedHistory) {
		t.Fatalf("convert: %v, want a SignedError", err)
	}
	if !slices.Equal(refused.IDs, []string{id}) {
		t.Errorf("IDs = %v, want [%s]", refused.IDs, id)
	}
	if len(nodes) > 0 {
		t.Errorf("%d nodes were written before the refusal", len(nodes))
	}
	if out := runGit(t, dir, "for-each-ref", "refs/tasker"); out != "" {
		t.Errorf("refs written under refs/tasker:\n%s", out)
	}
}
