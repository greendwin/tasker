package gitbug

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository/repotest"

	"github.com/greendwin/tasker/internal/testrepo"
)

func TestBoardStorageConformance(t *testing.T) {
	t.Parallel()

	fresh := func(t *testing.T) *boardStorage {
		repo := repotest.NewGoGitRepo(t, false)
		git := repo.RepoData.(*repository.GoGitRepo)
		return newBoardStorage(git, openBoardRef(git, repo.GitDir, repo.GitDir))
	}
	t.Run("RepoData", func(t *testing.T) { repotest.RepoDataTest(t, fresh(t)) })
	t.Run("UpdateRef", func(t *testing.T) { repotest.RepoDataUpdateRefTest(t, fresh(t)) })
	t.Run("Signature", func(t *testing.T) { repotest.RepoDataSignatureTest(t, fresh(t)) })
}

// openStorage opens one more handle on the repository in dir.
func openStorage(t *testing.T, dir string) *boardStorage {
	t.Helper()
	gitDir := filepath.Join(dir, ".git")
	repo, err := repository.OpenDefault(gitDir, "git-bug")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	git := repo.(*repository.ComposedRepo).RepoData.(*repository.GoGitRepo)
	return newBoardStorage(git, openBoardRef(git, gitDir, dir))
}

func hexKey(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func TestConcurrentWritesToDifferentEntitiesBothLand(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := testrepo.New(t)
	stores := []*boardStorage{openStorage(t, dir), openStorage(t, dir)}

	const perWriter = 20
	type write struct {
		key  string
		node repository.Hash
	}
	plans := make([][]write, len(stores))
	for i, s := range stores {
		for j := 0; j < perWriter; j++ {
			key := hexKey(t)
			plans[i] = append(plans[i], write{key, newNode(t, s.objects, key)})
		}
	}

	var wg sync.WaitGroup
	errs := make([][]error, len(stores))
	for i, s := range stores {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, w := range plans[i] {
				errs[i] = append(errs[i], s.UpdateRef(ctx, "bugs", w.key, "", w.node))
			}
		}()
	}
	wg.Wait()
	for i := range errs {
		for _, err := range errs[i] {
			if err != nil {
				t.Fatalf("writer %d: %v", i, err)
			}
		}
	}

	refs, err := stores[0].ListRefs(ctx, "bugs")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2*perWriter {
		t.Fatalf("got %d refs, want %d", len(refs), 2*perWriter)
	}
	for i := range plans {
		for _, w := range plans[i] {
			if refs[w.key] != w.node {
				t.Fatalf("ref %s = %q, want %q", w.key, refs[w.key], w.node)
			}
		}
	}
	if got := runGit(t, dir, "rev-list", "--count", "refs/tasker/data"); got != "40" {
		t.Fatalf("got %s board commits, want 40", got)
	}
	if got := runGit(t, dir, "rev-list", "--merges", "refs/tasker/data"); got != "" {
		t.Fatalf("board has merges: %s", got)
	}
}

// Every round a write can reach has a wait: a shift by the round alone
// overflows long before the last one.
func TestBackoffTakesEveryRound(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // no need to sit the waits out
	for round := range boardRetries {
		_ = backoff(ctx, round)
	}
}

// A slow writer beside a fast one loses many rounds in a row, and lands once
// the other pauses.
func TestWriteSurvivesManyLostRounds(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := testrepo.New(t)
	slow, fast := openStorage(t, dir), openStorage(t, dir)
	key := hexKey(t)
	node := newNode(t, slow.objects, key)

	const lost = 25
	rounds := 0
	err := slow.writeBoard(ctx, fixedMessage("slow"), func(root repository.Hash) (repository.Hash, bool, error) {
		if rounds++; rounds <= lost {
			other := hexKey(t)
			if err := fast.UpdateRef(ctx, "bugs", other, "", newNode(t, fast.objects, other)); err != nil {
				t.Fatal(err)
			}
		}
		next, err := boardWithHead(ctx, slow.objects, root, "bugs", key, node)
		return next, true, err
	})
	if err != nil {
		t.Fatalf("after %d rounds: %v", rounds, err)
	}
	refs, err := slow.ListRefs(ctx, "bugs")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != lost+1 || refs[key] != node {
		t.Errorf("got %d refs, %s = %q; want %d and %q", len(refs), key, refs[key], lost+1, node)
	}
}

func TestConcurrentWritesToOneEntityConflict(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := testrepo.New(t)
	a, b := openStorage(t, dir), openStorage(t, dir)
	key := hexKey(t)
	nodes := []repository.Hash{newNode(t, a.objects, "a"), newNode(t, b.objects, "b")}

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, s := range []*boardStorage{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = s.UpdateRef(ctx, "bugs", key, "", nodes[i])
		}()
	}
	wg.Wait()

	conflicts := 0
	for _, err := range errs {
		switch {
		case err == nil:
		case errors.Is(err, repository.ErrRefChanged):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	if conflicts != 1 {
		t.Fatalf("got %d conflicts (%v), want exactly 1", conflicts, errs)
	}
}

func TestWritesCreateNoPerEntityRefs(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := testrepo.New(t)
	s := openStorage(t, dir)
	k1, k2 := hexKey(t), hexKey(t)
	n1 := newNode(t, s.objects, "one")
	n2 := newNode(t, s.objects, "two", n1)
	for _, step := range []func() error{
		func() error { return s.UpdateRef(ctx, "bugs", k1, "", n1) },
		func() error { return s.UpdateRef(ctx, "bugs", k1, n1, n2) },
		func() error { return s.UpdateRef(ctx, "identities", k2, "", n1) },
		func() error { return s.RemoveRef(ctx, "identities", k2) },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}

	for ref := range strings.SplitSeq(runGit(t, dir, "for-each-ref", "--format=%(refname)"), "\n") {
		if ref != "refs/tasker/data" && !strings.HasPrefix(ref, "refs/heads/") {
			t.Errorf("unexpected ref %q", ref)
		}
	}
	if got := runGit(t, dir, "rev-list", "--count", "refs/tasker/data"); got != "4" {
		t.Fatalf("got %s board commits, want 4", got)
	}
	// removing what is not there writes nothing
	if err := s.RemoveRef(ctx, "identities", k2); err != nil {
		t.Fatal(err)
	}
	if got := runGit(t, dir, "rev-list", "--count", "refs/tasker/data"); got != "4" {
		t.Fatalf("got %s board commits after a no-op remove, want 4", got)
	}
	if got := runGit(t, dir, "log", "-1", "--format=%s", "refs/tasker/data"); got != "tasker: identities "+k2[:7] {
		t.Fatalf("got message %q", got)
	}
}

func TestTrackingRefsAreEmpty(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := openStorage(t, testrepo.New(t))
	k := hexKey(t)
	if err := s.UpdateRef(ctx, "bugs", k, "", newNode(t, s.objects, "x")); err != nil {
		t.Fatal(err)
	}
	refs, err := s.ListTrackingRefs(ctx, "origin", "bugs")
	if err != nil || len(refs) != 0 {
		t.Fatalf("got %v, %v; want empty", refs, err)
	}
	if _, err := s.ResolveTrackingRef(ctx, "origin", "bugs", k); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
	if err := s.RemoveTrackingRef(ctx, "origin", "bugs", k); err != nil {
		t.Fatal(err)
	}
}

func TestUnscopedWriteThatChangesNothingReadsNoIdentity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := openStorage(t, dir)
	appendConfig(t, dir, "\n[bad\n")
	err := s.writeBoard(context.Background(), fixedMessage(boardMessage("bugs", "ab12")),
		func(root repository.Hash) (repository.Hash, bool, error) { return root, false, nil })
	if err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestReadCommitOnABlobIsNotFound(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := openStorage(t, testrepo.New(t))
	blob, err := s.StoreData(ctx, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadCommit(ctx, blob); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// A tracking board, refs/tasker/remotes/<r>/data, is what ListTrackingRefs
// and ResolveTrackingRef read for remote r: the heads it held when written,
// not the board's later ones.
func TestTrackingRefsReadTheTrackingBoard(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := testrepo.New(t)
	s := openStorage(t, dir)
	pushed, local := hexKey(t), hexKey(t)
	node := newNode(t, s.objects, "pushed")
	if err := s.UpdateRef(ctx, "bugs", pushed, "", node); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "update-ref", "refs/tasker/remotes/origin/data", "refs/tasker/data")
	if err := s.UpdateRef(ctx, "bugs", local, "", newNode(t, s.objects, "local")); err != nil {
		t.Fatal(err)
	}

	refs, err := s.ListTrackingRefs(ctx, "origin", "bugs")
	if err != nil || len(refs) != 1 || refs[pushed] != node {
		t.Fatalf("ListTrackingRefs(origin) = %v, %v; want only %s at %s", refs, err, pushed, node)
	}
	if refs, err := s.ListTrackingRefs(ctx, "upstream", "bugs"); err != nil || len(refs) != 0 {
		t.Errorf("ListTrackingRefs(upstream) = %v, %v; want empty", refs, err)
	}
	if h, err := s.ResolveTrackingRef(ctx, "origin", "bugs", pushed); err != nil || h != node {
		t.Errorf("ResolveTrackingRef(%s) = %s, %v; want %s", pushed, h, err, node)
	}
	if _, err := s.ResolveTrackingRef(ctx, "origin", "bugs", local); !errors.Is(err, repository.ErrNotFound) {
		t.Errorf("ResolveTrackingRef(%s) = %v, want ErrNotFound", local, err)
	}
}
