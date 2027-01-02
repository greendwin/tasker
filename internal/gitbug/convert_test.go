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

	"github.com/greendwin/tasker/internal/gitbug/engine/cache"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

// withGitBug runs f on git-bug's own cache over dir, in git-bug's namespace,
// as the git-bug CLI would open it.
func withGitBug(t *testing.T, dir string, f func(c *cache.RepoCache)) {
	t.Helper()
	o, err := openObjects(dir, oldNamespace)
	if err != nil {
		t.Fatal(err)
	}
	c, err := cache.NewRepoCacheNoEvents(o.repo, nil)
	if err != nil {
		_ = o.repo.Close()
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	f(c)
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

// localHeads reads dir's local old heads.
func localHeads(t *testing.T, git *repository.GoGitRepo) oldHeads {
	t.Helper()
	refs, err := oldRefHashes(context.Background(), git)
	if err != nil {
		t.Fatal(err)
	}
	heads, _ := splitOldRefs(refs)
	return heads
}

// convertedTree writes the nodes of heads with convertNodes and returns the board
// tree holding every entity of heads, with its head at the node of its
// commit.
func convertedTree(ctx context.Context, git *repository.GoGitRepo, gitDir string, heads oldHeads, nodes map[repository.Hash]repository.Hash) (repository.Hash, error) {
	if err := convertNodes(ctx, git, gitDir, heads, nodes); err != nil {
		return "", err
	}
	root := repository.Hash("")
	for _, ns := range sortedKeys(heads) {
		for _, key := range sortedKeys(heads[ns]) {
			var err error
			if root, err = boardWithHead(ctx, git, root, ns, key, nodes[heads[ns][key]]); err != nil {
				return "", err
			}
		}
	}
	return root, nil
}

// convertLocal converts dir's local old refs with a fresh node map.
func convertLocal(t *testing.T, dir string) (repository.Hash, map[repository.Hash]repository.Hash, error) {
	t.Helper()
	git := oldGit(t, dir)
	nodes := map[repository.Hash]repository.Hash{}
	root, err := convertedTree(context.Background(), git, filepath.Join(dir, ".git"), localHeads(t, git), nodes)
	return root, nodes, err
}

func runGitIn(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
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

func TestConvertIsDeterministic(t *testing.T) {
	t.Parallel()

	a := testrepo.New(t)
	for _, title := range []string{"One", "Two"} {
		id := gitbugtest.Ticket(t, a, title, "body")
		gitbugtest.Label(t, a, id, "t:status:wip")
		gitbugtest.Comment(t, a, id, "a note on "+title)
	}
	b := testrepo.New(t)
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

	// A node map an earlier call filled, here with one task's commits, gives
	// the same tree as a fresh one.
	ctx := context.Background()
	git := oldGit(t, a)
	heads := localHeads(t, git)
	first := sortedKeys(heads[bugsNamespace])[0]
	nodes := map[repository.Hash]repository.Hash{}
	if _, err := convertedTree(ctx, git, filepath.Join(a, ".git"), oldHeads{bugsNamespace: {first: heads[bugsNamespace][first]}}, nodes); err != nil {
		t.Fatal(err)
	}
	if len(nodes) == 0 {
		t.Fatal("the first call converted no commits")
	}
	rootShared, err := convertedTree(ctx, git, filepath.Join(a, ".git"), heads, nodes)
	if err != nil {
		t.Fatal(err)
	}
	if rootShared != rootA {
		t.Errorf("root with a filled node map = %q, with a fresh one %q; want the same tree", rootShared, rootA)
	}
}

func TestConvertMergeHistoryParentsFirst(t *testing.T) {
	t.Parallel()

	a := testrepo.New(t)
	id := gitbugtest.Ticket(t, a, "Shared", "")
	b := testrepo.New(t)
	runGit(t, b, "fetch", "--quiet", a, "refs/bugs/*:refs/bugs/*", "refs/identities/*:refs/identities/*")
	runGit(t, b, "config", "git-bug.identity", runGit(t, a, "config", "git-bug.identity"))
	ctx := context.Background()
	withGitBug(t, a, func(c *cache.RepoCache) {
		cached, err := c.Bugs().Resolve(ctx, entity.Id(id))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cached.SetTitle(ctx, "Renamed in A"); err != nil {
			t.Fatal(err)
		}
		if err := cached.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	})
	gitbugtest.Label(t, b, id, "from-b")
	runGit(t, b, "fetch", "--quiet", a,
		"refs/bugs/*:refs/remotes/origin/bugs/*", "refs/identities/*:refs/remotes/origin/identities/*")

	var want []any
	withGitBug(t, b, func(c *cache.RepoCache) {
		for res := range c.MergeAll(ctx, "origin") {
			if res.Err != nil || res.Status == entity.MergeStatusInvalid {
				t.Fatalf("merge %s: %v %s", res.Id, res.Err, res.Reason)
			}
		}
		ids := c.Bugs().AllIds()
		if len(ids) != 1 {
			t.Fatalf("git-bug has %d tickets, want 1", len(ids))
		}
		cached, err := c.Bugs().Resolve(ctx, ids[0])
		if err != nil {
			t.Fatal(err)
		}
		s := toTaskSnapshot(cached.Snapshot())
		if s.Title != "Renamed in A" || !slices.Contains(s.Labels, "from-b") {
			t.Fatalf("the merged ticket is %+v, want both edits", s)
		}
		want = append(want, s)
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

// pgpSig, sshSig and x509Sig are stand-in signatures as a gpgsig header holds
// them: git-bug reads the PGP armor and fails on the SSH and x509 ones.
const (
	pgpSig  = "-----BEGIN PGP SIGNATURE-----\n\neA==\n-----END PGP SIGNATURE-----"
	sshSig  = "-----BEGIN SSH SIGNATURE-----\nU1NIU0lH\n-----END SSH SIGNATURE-----"
	x509Sig = "-----BEGIN SIGNED MESSAGE-----\nMIIB\n-----END SIGNED MESSAGE-----"
)

// signedCommit writes, with git hash-object, a commit with head's tree, head
// as its parent and sig in its gpgsig header, and returns its hash.
func signedCommit(t *testing.T, dir, head, sig string) string {
	t.Helper()
	tree := runGit(t, dir, "rev-parse", head+"^{tree}")
	raw := "tree " + tree + "\n" +
		"parent " + head + "\n" +
		"author Test User <test@example.com> 1700000000 +0000\n" +
		"committer Test User <test@example.com> 1700000000 +0000\n" +
		"gpgsig " + strings.ReplaceAll(sig, "\n", "\n ") + "\n" +
		"\n" +
		"signed\n"
	return runGitIn(t, dir, raw, "hash-object", "-t", "commit", "-w", "--stdin")
}

// signTask puts a commit signed with sig on top of the old task id.
func signTask(t *testing.T, dir, id, sig string) {
	t.Helper()
	head := runGit(t, dir, "rev-parse", "refs/bugs/"+id)
	runGit(t, dir, "update-ref", "refs/bugs/"+id, signedCommit(t, dir, head, sig), head)
}

// expectSignedConvert converts dir's local old refs and checks the conversion
// was refused naming exactly ids, with nothing written.
func expectSignedConvert(t *testing.T, dir string, ids ...string) {
	t.Helper()
	_, nodes, err := convertLocal(t, dir)
	var refused *SignedError
	if !errors.As(err, &refused) || !errors.Is(err, ErrSignedHistory) {
		t.Fatalf("convert: %v, want a SignedError", err)
	}
	if !slices.Equal(refused.IDs, ids) {
		t.Errorf("IDs = %v, want %v", refused.IDs, ids)
	}
	if len(nodes) > 0 {
		t.Errorf("%d nodes were written before the refusal", len(nodes))
	}
	if out := runGit(t, dir, "for-each-ref", "refs/tasker"); out != "" {
		t.Errorf("refs written under refs/tasker:\n%s", out)
	}
}

func TestConvertRefusesSignedHistory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "Signed", "")
	signTask(t, dir, id, pgpSig)

	expectSignedConvert(t, dir, "bugs/"+id)
}

// git-bug cannot read an SSH signature as PGP armor; it is refused all the
// same, beside a PGP one.
func TestConvertRefusesSSHSignature(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ssh := gitbugtest.Ticket(t, dir, "Signed with SSH", "")
	pgp := gitbugtest.Ticket(t, dir, "Signed with PGP", "")
	signTask(t, dir, ssh, sshSig)
	signTask(t, dir, pgp, pgpSig)

	want := []string{"bugs/" + ssh, "bugs/" + pgp}
	slices.Sort(want)
	expectSignedConvert(t, dir, want...)
}

// An x509 (gpgsm) signature is refused like an SSH one.
func TestConvertRefusesX509Signature(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "Signed with x509", "")
	signTask(t, dir, id, x509Sig)
	expectSignedConvert(t, dir, "bugs/"+id)
}

// A bug and an identity with the same key, both signed, are two entries.
func TestSignedErrorKeepsNamespaces(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "Signed", "")
	head := runGit(t, dir, "rev-parse", "refs/bugs/"+id)
	signed := repository.Hash(signedCommit(t, dir, head, pgpSig))
	heads := oldHeads{
		bugsNamespace: {id: signed},
		"identities":  {id: signed},
	}

	err := convertNodes(context.Background(), oldGit(t, dir), filepath.Join(dir, ".git"), heads, map[repository.Hash]repository.Hash{})
	var refused *SignedError
	if !errors.As(err, &refused) {
		t.Fatalf("convertNodes: %v, want a SignedError", err)
	}
	if want := []string{"bugs/" + id, "identities/" + id}; !slices.Equal(refused.IDs, want) {
		t.Errorf("IDs = %v, want %v", refused.IDs, want)
	}
}
