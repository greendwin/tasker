package gitbug

import (
	"bytes"
	"container/list"
	"context"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/git-bug/git-bug/repository"
)

// objectCacheBudget bounds what one cachedObjects holds, in approximate bytes:
// enough for the board trees and node blobs a command works on, small enough
// for the long-lived MCP server.
const objectCacheBudget = 8 << 20

// objectCacheMaxBlob is the largest blob cachedObjects keeps; a larger one
// would push out many trees for a read that is rarely repeated.
const objectCacheMaxBlob = 256 << 10

// treeEntryCost is the approximate size of one cached tree entry.
const treeEntryCost = 96

// cachedObjects is the GoGitRepo the board reads and writes objects through,
// with an LRU of the blobs and trees it stored or read. Git objects never
// change under a hash, so a hit is always current.
//
// It exists for the objects a write stores and the next read wants back at
// once: git-bug resolves every ref it just moved, which walks the board trees
// the write produced. go-git opens a loose object's file before it looks in
// its own cache, and on Windows the first open of a fresh file is where the
// virus scanner spends its time.
type cachedObjects struct {
	*repository.GoGitRepo

	mu    sync.Mutex
	order *list.List // of *cachedObject, most recently used first
	byKey map[cacheKey]*list.Element
	size  int
}

type cacheKey struct {
	tree bool
	hash repository.Hash
}

type cachedObject struct {
	key     cacheKey
	data    []byte                 // for a blob
	entries []repository.TreeEntry // for a tree, in git's order
	cost    int
}

func newCachedObjects(repo *repository.GoGitRepo) *cachedObjects {
	return &cachedObjects{GoGitRepo: repo, order: list.New(), byKey: map[cacheKey]*list.Element{}}
}

func (c *cachedObjects) StoreData(ctx context.Context, data []byte) (repository.Hash, error) {
	h, err := c.GoGitRepo.StoreData(ctx, data)
	if err == nil && len(data) <= objectCacheMaxBlob {
		c.put(&cachedObject{key: cacheKey{hash: h}, data: bytes.Clone(data), cost: len(data)})
	}
	return h, err
}

func (c *cachedObjects) ReadData(ctx context.Context, hash repository.Hash) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if o := c.get(cacheKey{hash: hash}); o != nil {
		return io.NopCloser(bytes.NewReader(o.data)), nil
	}
	rc, err := c.GoGitRepo.ReadData(ctx, hash)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	if len(data) <= objectCacheMaxBlob {
		c.put(&cachedObject{key: cacheKey{hash: hash}, data: data, cost: len(data)})
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (c *cachedObjects) StoreTree(ctx context.Context, mapping []repository.TreeEntry) (repository.Hash, error) {
	h, err := c.GoGitRepo.StoreTree(ctx, mapping)
	if err != nil {
		return h, err
	}
	// What ReadTree would answer: git's order, and every non-tree a blob.
	entries := slices.Clone(mapping)
	for i := range entries {
		if entries[i].ObjectType != repository.Tree {
			entries[i].ObjectType = repository.Blob
		}
	}
	slices.SortStableFunc(entries, func(a, b repository.TreeEntry) int {
		return strings.Compare(gitTreeName(a), gitTreeName(b))
	})
	c.putTree(h, entries)
	return h, nil
}

// ReadTree reads a tree, or a commit's tree, as GoGitRepo.ReadTree does. The
// caller owns the returned slice.
func (c *cachedObjects) ReadTree(ctx context.Context, hash repository.Hash) ([]repository.TreeEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if o := c.get(cacheKey{tree: true, hash: hash}); o != nil {
		return slices.Clone(o.entries), nil
	}
	entries, err := c.GoGitRepo.ReadTree(ctx, hash)
	if err != nil {
		return nil, err
	}
	c.putTree(hash, slices.Clone(entries))
	return entries, nil
}

// gitTreeName is the name git sorts a tree entry by: a directory's with a
// trailing slash.
func gitTreeName(e repository.TreeEntry) string {
	if e.ObjectType == repository.Tree {
		return e.Name + "/"
	}
	return e.Name
}

func (c *cachedObjects) putTree(hash repository.Hash, entries []repository.TreeEntry) {
	c.put(&cachedObject{key: cacheKey{tree: true, hash: hash}, entries: entries, cost: treeEntryCost * (len(entries) + 1)})
}

func (c *cachedObjects) get(k cacheKey) *cachedObject {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.byKey[k]
	if !ok {
		return nil
	}
	c.order.MoveToFront(e)
	return e.Value.(*cachedObject)
}

func (c *cachedObjects) put(o *cachedObject) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.byKey[o.key]; ok {
		c.order.MoveToFront(e)
		return
	}
	c.byKey[o.key] = c.order.PushFront(o)
	c.size += o.cost
	for c.size > objectCacheBudget {
		last := c.order.Back()
		old := c.order.Remove(last).(*cachedObject)
		delete(c.byKey, old.key)
		c.size -= old.cost
	}
}
