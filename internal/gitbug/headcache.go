// This file holds headCache: the heads of a board's entities, kept by the hash
// of the tree each was read from.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// headCache reads the heads of a board and keeps them, so that reading the
// next state of the board reads only the trees that differ. A tree's hash
// names its content, so nothing kept is ever out of date.
type headCache struct {
	objects objectStore
	ref     string // the board ref's name, for error texts

	mu sync.Mutex // guards the rest
	// root is the board tree read last, rootEntries its entries.
	root        repository.Hash
	rootEntries []repository.TreeEntry
	namespaces  map[string]cachedNamespace
}

type cachedNamespace struct {
	tree   repository.Hash
	shards map[string]cachedShard
}

type cachedShard struct {
	tree    repository.Hash
	folders map[string]cachedFolder
}

type cachedFolder struct{ tree, head repository.Hash }

func newHeadCache(objects objectStore, ref string) *headCache {
	return &headCache{objects: objects, ref: ref, namespaces: map[string]cachedNamespace{}}
}

// list is the heads of ns in the board tree root, empty when root is "" (no
// board). The map is the caller's.
func (c *headCache) list(ctx context.Context, root repository.Hash, ns string) (map[string]repository.Hash, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, err := c.read(ctx, root, ns)
	if err != nil {
		return nil, err
	}
	heads := map[string]repository.Hash{}
	for _, shard := range n.shards {
		for key, folder := range shard.folders {
			heads[key] = folder.head
		}
	}
	return heads, nil
}

// head is the head of ns/key in the board tree root, "" when absent (or when
// root is ""). Before the first list of ns it reads only the key's own path:
// one head is not worth reading a whole board for.
func (c *headCache) head(ctx context.Context, root repository.Hash, ns, key string) (repository.Hash, error) {
	if _, err := entityPath(ns, key); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, listed := c.namespaces[ns]; !listed {
		return boardHead(ctx, c.objects, c.ref, root, ns, key)
	}
	n, err := c.read(ctx, root, ns)
	if err != nil {
		// Another entity that cannot be read is no matter of this one's.
		return boardHead(ctx, c.objects, c.ref, root, ns, key)
	}
	return n.shards[key[:2]].folders[key].head, nil
}

// read is ns in the board tree root, taking every tree that is as it was from
// what the cache holds. The cache changes only once all of ns is read. Called
// under mu.
func (c *headCache) read(ctx context.Context, root repository.Hash, ns string) (cachedNamespace, error) {
	if root == "" {
		return cachedNamespace{}, nil
	}
	if root != c.root {
		entries, err := c.objects.ReadTree(ctx, root)
		if err != nil {
			return cachedNamespace{}, fmt.Errorf("tasker: %s: %w", c.ref, err)
		}
		c.root, c.rootEntries = root, entries
	}
	i := indexOf(c.rootEntries, ns)
	if i < 0 {
		return cachedNamespace{}, nil
	}
	tree := c.rootEntries[i].Hash
	old := c.namespaces[ns]
	if old.tree == tree {
		return old, nil
	}
	shards, err := c.objects.ReadTree(ctx, tree)
	if err != nil {
		return cachedNamespace{}, fmt.Errorf("tasker: %s: namespace %s: %w", c.ref, ns, err)
	}
	next := cachedNamespace{tree: tree, shards: make(map[string]cachedShard, len(shards))}
	for _, e := range shards {
		shard := old.shards[e.Name]
		if shard.tree != e.Hash {
			if shard, err = c.readShard(ctx, ns, e, shard); err != nil {
				return cachedNamespace{}, err
			}
		}
		next.shards[e.Name] = shard
	}
	c.namespaces[ns] = next
	return next, nil
}

// readShard reads the shard e of ns, of which the cache holds old.
func (c *headCache) readShard(ctx context.Context, ns string, e repository.TreeEntry, old cachedShard) (cachedShard, error) {
	folders, err := c.objects.ReadTree(ctx, e.Hash)
	if err != nil {
		return cachedShard{}, fmt.Errorf("tasker: %s: shard %s/%s: %w", c.ref, ns, e.Name, err)
	}
	next := cachedShard{tree: e.Hash, folders: make(map[string]cachedFolder, len(folders))}
	for _, f := range folders {
		folder := old.folders[f.Name]
		if folder.tree != f.Hash {
			files, err := c.objects.ReadTree(ctx, f.Hash)
			if err != nil {
				return cachedShard{}, entityErr(c.ref, ns, f.Name, err)
			}
			i := indexOf(files, boardHeadName)
			if i < 0 {
				return cachedShard{}, entityErr(c.ref, ns, f.Name, errors.New("no head"))
			}
			head, err := readHead(ctx, c.objects, c.ref, files[i].Hash, ns, f.Name)
			if err != nil {
				return cachedShard{}, err
			}
			folder = cachedFolder{tree: f.Hash, head: head}
		}
		next.folders[f.Name] = folder
	}
	return next, nil
}
