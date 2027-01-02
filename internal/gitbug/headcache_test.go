package gitbug

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository/repotest"
)

// countingStore counts the tree reads that go through it and fails those of
// the tree broken.
type countingStore struct {
	objectStore
	trees  int
	broken repository.Hash
}

func (c *countingStore) ReadTree(ctx context.Context, h repository.Hash) ([]repository.TreeEntry, error) {
	c.trees++
	if h == c.broken {
		return nil, errors.New("broken tree")
	}
	return c.objectStore.ReadTree(ctx, h)
}

// shardedBoard is a board of bugs in shards shards of two bugs each, and their
// heads.
func shardedBoard(t *testing.T, s objectStore, shards int) (repository.Hash, map[string]repository.Hash) {
	t.Helper()
	var root repository.Hash
	heads := map[string]repository.Hash{}
	for i := range shards {
		for _, tail := range []string{"01", "02"} {
			key := fmt.Sprintf("%02x%s", i, tail)
			heads[key] = newNode(t, s, key)
			var err error
			if root, err = boardWithHead(t.Context(), s, root, "bugs", key, heads[key]); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root, heads
}

func TestHeadCacheReadsOnlyChangedFolders(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := repotest.NewGoGitRepo(t, false)
	root, want := shardedBoard(t, r, 10)
	s := &countingStore{objectStore: r}
	c := newHeadCache(s, boardRefName)
	list := func(root repository.Hash, maxReads int) {
		t.Helper()
		s.trees = 0
		got, err := c.list(ctx, root, "bugs")
		if err != nil || !maps.Equal(got, want) {
			t.Fatalf("got %v, %v; want %v", got, err, want)
		}
		if s.trees > maxReads {
			t.Fatalf("%d tree reads, want at most %d", s.trees, maxReads)
		}
	}
	list(root, 32) // root, namespace, 10 shards, 20 folders
	list(root, 0)

	want["0301"] = newNode(t, r, "new", want["0301"])
	root, err := boardWithHead(ctx, r, root, "bugs", "0301", want["0301"])
	if err != nil {
		t.Fatal(err)
	}
	list(root, 4) // root, namespace, shard, folder

	delete(want, "0402")
	if root, _, err = boardWithout(ctx, r, root, "bugs", "0402"); err != nil {
		t.Fatal(err)
	}
	list(root, 3) // the folder left in the shard is known

	s.trees = 0
	for key, h := range want {
		if got, err := c.head(ctx, root, "bugs", key); err != nil || got != h {
			t.Fatalf("%s: %q, %v", key, got, err)
		}
	}
	if s.trees != 0 {
		t.Fatalf("%d tree reads for known heads", s.trees)
	}
}

func TestHeadCacheHeadDoesNotListTheBoard(t *testing.T) {
	t.Parallel()

	r := repotest.NewGoGitRepo(t, false)
	root, want := shardedBoard(t, r, 10)
	s := &countingStore{objectStore: r}
	got, err := newHeadCache(s, boardRefName).head(t.Context(), root, "bugs", "0301")
	if err != nil || got != want["0301"] {
		t.Fatalf("got %q, %v", got, err)
	}
	if s.trees > 4 {
		t.Fatalf("%d tree reads for one head", s.trees)
	}
}

func TestHeadCacheAbsentHeads(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := repotest.NewGoGitRepo(t, false)
	root, _ := shardedBoard(t, r, 1)
	c := newHeadCache(r, boardRefName)
	for _, listed := range []bool{false, true} {
		if listed {
			if _, err := c.list(ctx, root, "bugs"); err != nil {
				t.Fatal(err)
			}
		}
		for _, key := range []string{"0099", "ff01"} {
			if h, err := c.head(ctx, root, "bugs", key); err != nil || h != "" {
				t.Errorf("listed %v, %s: %q, %v", listed, key, h, err)
			}
		}
		if _, err := c.head(ctx, root, "bugs", "a"); err == nil {
			t.Errorf("listed %v: a key too short to shard gave no error", listed)
		}
		if h, err := c.head(ctx, "", "bugs", "0001"); err != nil || h != "" {
			t.Errorf("listed %v, no board: %q, %v", listed, h, err)
		}
	}
	for _, at := range []struct {
		root repository.Hash
		ns   string
	}{{"", "bugs"}, {root, "identities"}} {
		if got, err := c.list(ctx, at.root, at.ns); err != nil || len(got) != 0 {
			t.Errorf("%q %s: %v, %v", at.root, at.ns, got, err)
		}
	}
}

// A listing that fails halfway leaves the cache as it was, and the next one
// that can be read is whole.
func TestHeadCacheSurvivesAFailedListing(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := repotest.NewGoGitRepo(t, false)
	before, _ := shardedBoard(t, r, 5)
	s := &countingStore{objectStore: r}
	c := newHeadCache(s, boardRefName)
	if _, err := c.list(ctx, before, "bugs"); err != nil {
		t.Fatal(err)
	}
	after, want := shardedBoard(t, r, 10)
	s.broken = subtree(t, r, after, "bugs", "07", "0702")
	if _, err := c.list(ctx, after, "bugs"); err == nil {
		t.Fatal("no error for a broken tree")
	}
	if h, err := c.head(ctx, after, "bugs", "0801"); err != nil || h != want["0801"] {
		t.Fatalf("a head beside the broken one: %q, %v", h, err)
	}
	s.broken = ""
	if got, err := c.list(ctx, after, "bugs"); err != nil || !maps.Equal(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
}

func TestReadDataTreeReadsATreeOnce(t *testing.T) {
	t.Parallel()

	r := repotest.NewGoGitRepo(t, false)
	plain := dataTree(t, r, "1")
	s := &countingStore{objectStore: r}
	if _, err := readDataTree(t.Context(), s, plain); err != nil || s.trees != 1 {
		t.Fatalf("%d tree reads, %v", s.trees, err)
	}
	n := newNode(t, r, "1")
	s.trees = 0
	if got, err := readDataTree(t.Context(), s, n); err != nil || s.trees != 2 || len(got) == 0 {
		t.Fatalf("a node: %v, %d tree reads, %v", got, s.trees, err)
	}
}
