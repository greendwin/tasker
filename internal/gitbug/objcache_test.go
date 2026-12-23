package gitbug

import (
	"context"
	"io"
	"slices"
	"testing"

	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/testrepo"
)

func openCachedObjects(t *testing.T) *cachedObjects {
	t.Helper()
	return openStorage(t, testrepo.New(t)).objects
}

// A tree read back from the cache is what git itself would answer: git's
// order, where a directory sorts as if its name ended in a slash.
func TestCachedTreeReadsBackAsGitStoredIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := openCachedObjects(t)

	blob, err := c.StoreData(ctx, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	sub, err := c.StoreTree(ctx, []repository.TreeEntry{{ObjectType: repository.Blob, Hash: blob, Name: "f"}})
	if err != nil {
		t.Fatal(err)
	}
	// "a" the tree sorts as "a/", after "a.b" and "a-b"; "a0" sorts after it.
	mapping := []repository.TreeEntry{
		{ObjectType: repository.Blob, Hash: blob, Name: "a0"},
		{ObjectType: repository.Tree, Hash: sub, Name: "a"},
		{ObjectType: repository.Blob, Hash: blob, Name: "a.b"},
		{ObjectType: repository.Blob, Hash: blob, Name: "a-b"},
	}
	h, err := c.StoreTree(ctx, mapping)
	if err != nil {
		t.Fatal(err)
	}

	cached, err := c.ReadTree(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := c.GoGitRepo.ReadTree(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cached, stored) {
		t.Fatalf("cached tree\n%v\nwant what git stored\n%v", cached, stored)
	}
}

// Callers own what they get: changing a returned tree or the stored mapping
// does not change the next read.
func TestCachedTreeIsACopy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := openCachedObjects(t)

	blob, err := c.StoreData(ctx, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	mapping := []repository.TreeEntry{{ObjectType: repository.Blob, Hash: blob, Name: "f"}}
	h, err := c.StoreTree(ctx, mapping)
	if err != nil {
		t.Fatal(err)
	}
	mapping[0].Name = "changed"
	got, err := c.ReadTree(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	got[0].Name = "changed too"
	again, err := c.ReadTree(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	if again[0].Name != "f" {
		t.Fatalf("entry name %q, want f", again[0].Name)
	}
}

// A blob's hash is not a tree and a tree's is not a blob, cached or not: the
// board learns an object's type from which read fails.
func TestCacheKeepsBlobsAndTreesApart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := openCachedObjects(t)

	blob, err := c.StoreData(ctx, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := c.StoreTree(ctx, []repository.TreeEntry{{ObjectType: repository.Blob, Hash: blob, Name: "f"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReadTree(ctx, blob); err == nil {
		t.Error("ReadTree of a blob succeeded")
	}
	if rc, err := c.ReadData(ctx, tree); err == nil {
		_ = rc.Close()
		t.Error("ReadData of a tree succeeded")
	}
	rc, err := c.ReadData(ctx, blob)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if data, _ := io.ReadAll(rc); string(data) != "x" {
		t.Fatalf("blob %q, want x", data)
	}
}

// The cache stays within its budget, dropping the least recently used.
func TestCacheEvictsTheLeastRecentlyUsed(t *testing.T) {
	t.Parallel()
	c := newCachedObjects(nil)
	big := make([]byte, objectCacheBudget/4)
	for i := range 5 {
		c.put(&cachedObject{key: cacheKey{hash: repository.Hash(string(rune('a' + i)))}, data: big, cost: len(big)})
		if i == 3 {
			c.get(cacheKey{hash: "a"}) // a is used again; b is now the oldest
		}
	}
	if c.size > objectCacheBudget {
		t.Fatalf("size %d over the budget %d", c.size, objectCacheBudget)
	}
	if c.get(cacheKey{hash: "b"}) != nil {
		t.Error("b, the least recently used, is still cached")
	}
	for _, k := range []repository.Hash{"a", "c", "d", "e"} {
		if c.get(cacheKey{hash: k}) == nil {
			t.Errorf("%s was evicted", k)
		}
	}
}
