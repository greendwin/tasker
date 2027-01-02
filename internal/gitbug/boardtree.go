// This file edits the board tree: one git tree per namespace at the board root,
// each holding sharded entity folders:
//
//	<ns>/<key[0:2]>/<key>/head            blob "<node hash>\n"
//	<ns>/<key[0:2]>/<key>/nodes/<hash>/   node trees (see node.go), flat
//
// Paths here are git tree paths, always separated by "/".
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

const (
	boardHeadName  = "head"
	boardNodesName = "nodes"
)

var errBadEntityName = errors.New("tasker: bad entity name")

// badNamePart reports a part that is "." or "..", or holds "/", NUL or a control character.
func badNamePart(s string) bool {
	return s == "." || s == ".." || strings.ContainsFunc(s, func(r rune) bool { return r == '/' || r < 0x20 || r == 0x7f })
}

// entityPath is "<ns>/<key[0:2]>/<key>"; error for a bad name or len(key) < 2.
func entityPath(ns, key string) (string, error) {
	if ns == "" || badNamePart(ns) || badNamePart(key) {
		return "", fmt.Errorf("%w: namespace %q, key %q", errBadEntityName, ns, key)
	}
	if len(key) < 2 {
		return "", fmt.Errorf("tasker: entity id %q is too short to shard", key)
	}
	return ns + "/" + key[:2] + "/" + key, nil
}

// editTree applies edit to the entries of the tree at path below h ("" is an
// empty tree), rewriting only the trees on the way. It returns "" when the
// result is empty, so callers drop empty trees.
func editTree(ctx context.Context, s objectStore, h repository.Hash, path []string,
	edit func(entries []repository.TreeEntry) ([]repository.TreeEntry, error)) (repository.Hash, error) {
	var entries []repository.TreeEntry
	if h != "" {
		var err error
		if entries, err = s.ReadTree(ctx, h); err != nil {
			return "", err
		}
	}
	if len(path) == 0 {
		var err error
		if entries, err = edit(entries); err != nil {
			return "", err
		}
	} else {
		idx := indexOf(entries, path[0])
		var child repository.Hash
		if idx >= 0 {
			child = entries[idx].Hash
		}
		next, err := editTree(ctx, s, child, path[1:], edit)
		if err != nil {
			return "", err
		}
		entries = setEntry(entries, repository.TreeEntry{ObjectType: repository.Tree, Hash: next, Name: path[0]})
	}
	if len(entries) == 0 {
		return "", nil
	}
	return s.StoreTree(ctx, entries)
}

func indexOf(entries []repository.TreeEntry, name string) int {
	for i, e := range entries {
		if e.Name == name {
			return i
		}
	}
	return -1
}

// setEntry replaces or appends e; an entry with an empty hash is removed.
func setEntry(entries []repository.TreeEntry, e repository.TreeEntry) []repository.TreeEntry {
	out := make([]repository.TreeEntry, 0, len(entries)+1)
	for _, x := range entries {
		if x.Name != e.Name {
			out = append(out, x)
		}
	}
	if e.Hash != "" {
		out = append(out, e)
	}
	return out
}

// boardHeads lists the heads of one namespace; root "" (no board) gives an empty map.
func boardHeads(ctx context.Context, s objectStore, ref string, root repository.Hash, ns string) (map[string]repository.Hash, error) {
	return newHeadCache(s, ref).list(ctx, root, ns)
}

// boardHead is the head of ns/key in the board tree root, "" when absent
// (or when root is "").
func boardHead(ctx context.Context, s objectStore, ref string, root repository.Hash, ns, key string) (repository.Hash, error) {
	p, err := entityPath(ns, key)
	if err != nil {
		return "", err
	}
	h := root
	for _, name := range append(strings.Split(p, "/"), boardHeadName) {
		if h == "" {
			return "", nil
		}
		entries, err := s.ReadTree(ctx, h)
		if err != nil {
			return "", entityErr(ref, ns, key, err)
		}
		i := indexOf(entries, name)
		if i < 0 {
			return "", nil
		}
		h = entries[i].Hash
	}
	return readHead(ctx, s, ref, h, ns, key)
}

// readHead reads the head blob of ns/key; errors name the board ref and the entity.
func readHead(ctx context.Context, s objectStore, ref string, blob repository.Hash, ns, key string) (repository.Hash, error) {
	raw, err := readBlob(ctx, s, blob)
	if err != nil {
		return "", entityErr(ref, ns, key, err)
	}
	text := strings.TrimSuffix(string(raw), "\n")
	if !validHash(text) {
		return "", entityErr(ref, ns, key, fmt.Errorf("malformed head %q", strings.TrimSpace(string(raw))))
	}
	return repository.Hash(text), nil
}

// validHash reports whether s is a full SHA-1 hash in lower-case hex. SHA-1
// only: open refuses a SHA-256 repository (see checkRepoFormat).
func validHash(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func entityErr(ref, ns, key string, err error) error {
	return fmt.Errorf("tasker: %s: entity %s/%s: %w", ref, ns, key, err)
}

// boardWithHead sets ns/key's head and copies head and every ancestor node not yet in the
// entity's nodes/ (walking parents until a node already present). root "" starts empty.
func boardWithHead(ctx context.Context, s objectStore, root repository.Hash, ns, key string, head repository.Hash) (repository.Hash, error) {
	return boardWithHeads(ctx, s, root, ns, map[string]repository.Hash{key: head})
}

// boardWithHeads is boardWithHead for many keys of ns, writing each tree on
// their paths once.
func boardWithHeads(ctx context.Context, s objectStore, root repository.Hash, ns string, heads map[string]repository.Hash) (repository.Hash, error) {
	return builtShards{}.withHeads(ctx, s, root, ns, heads)
}

// builtShards is, by name, the shards of one namespace that withHeads built
// last. A write that builds its board again on top of another writer's needs to
// build only the shards that the other writer changed.
type builtShards map[string]builtShard

type builtShard struct {
	from, to repository.Hash // the shard's tree before and after
	heads    string          // the keys set in it and their heads
}

// withHeads is boardWithHeads taking from b the shards that would come out the
// same, and keeping there those it builds.
func (b builtShards) withHeads(ctx context.Context, s objectStore, root repository.Hash, ns string, heads map[string]repository.Hash) (repository.Hash, error) {
	shards := map[string][]string{}
	for _, key := range slices.Sorted(maps.Keys(heads)) {
		if _, err := entityPath(ns, key); err != nil {
			return "", err
		}
		shards[key[:2]] = append(shards[key[:2]], key)
	}
	if len(shards) == 0 {
		return root, nil
	}
	return editTree(ctx, s, root, []string{ns}, func(entries []repository.TreeEntry) ([]repository.TreeEntry, error) {
		for _, shard := range slices.Sorted(maps.Keys(shards)) {
			keys := shards[shard]
			next := builtShard{from: childHash(entries, shard)}
			for _, key := range keys {
				next.heads += key + " " + heads[key].String() + "\n"
			}
			if last, ok := b[shard]; ok && last.from == next.from && last.heads == next.heads {
				next = last
			} else {
				var err error
				next.to, err = editTree(ctx, s, next.from, nil, func(folders []repository.TreeEntry) ([]repository.TreeEntry, error) {
					return editChildren(ctx, s, folders, keys, func(key string, files []repository.TreeEntry) ([]repository.TreeEntry, error) {
						files, err := entityWithHead(ctx, s, files, heads[key])
						if err != nil {
							return nil, fmt.Errorf("%s/%s: %w", ns, key, err)
						}
						return files, nil
					})
				})
				if err != nil {
					return nil, err
				}
				b[shard] = next
			}
			entries = setEntry(entries, repository.TreeEntry{ObjectType: repository.Tree, Hash: next.to, Name: shard})
		}
		return entries, nil
	})
}

// shardTrees is the tree of every shard of ns in the board tree root, by the
// shard's name; none when root is "" (no board).
func shardTrees(ctx context.Context, s objectStore, root repository.Hash, ns string) (map[string]repository.Hash, error) {
	trees := map[string]repository.Hash{}
	if root == "" {
		return trees, nil
	}
	entries, err := s.ReadTree(ctx, root)
	if err != nil {
		return nil, err
	}
	tree := childHash(entries, ns)
	if tree == "" {
		return trees, nil
	}
	if entries, err = s.ReadTree(ctx, tree); err != nil {
		return nil, err
	}
	for _, e := range entries {
		trees[e.Name] = e.Hash
	}
	return trees, nil
}

// childHash is the hash of the entry called name, "" when there is none.
func childHash(entries []repository.TreeEntry, name string) repository.Hash {
	if i := indexOf(entries, name); i >= 0 {
		return entries[i].Hash
	}
	return ""
}

// editChildren applies edit to the entries of each tree of entries that names
// lists, one that is not there yet being empty.
func editChildren(ctx context.Context, s objectStore, entries []repository.TreeEntry, names []string,
	edit func(name string, entries []repository.TreeEntry) ([]repository.TreeEntry, error)) ([]repository.TreeEntry, error) {
	for _, name := range names {
		next, err := editTree(ctx, s, childHash(entries, name), nil, func(entries []repository.TreeEntry) ([]repository.TreeEntry, error) {
			return edit(name, entries)
		})
		if err != nil {
			return nil, err
		}
		entries = setEntry(entries, repository.TreeEntry{ObjectType: repository.Tree, Hash: next, Name: name})
	}
	return entries, nil
}

// entityWithHead is the entries of an entity's folder with its head at head
// and the nodes it lacked.
func entityWithHead(ctx context.Context, s objectStore, entries []repository.TreeEntry, head repository.Hash) ([]repository.TreeEntry, error) {
	var nodes []repository.TreeEntry
	if i := indexOf(entries, boardNodesName); i >= 0 {
		var err error
		if nodes, err = s.ReadTree(ctx, entries[i].Hash); err != nil {
			return nil, err
		}
	}
	have := make(map[string]bool, len(nodes))
	for _, e := range nodes {
		have[e.Name] = true
	}
	stack := []repository.Hash{head}
	for len(stack) > 0 {
		h := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if have[string(h)] {
			continue
		}
		n, ok, err := readNode(ctx, s, h)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("tasker: %s is not a node tree", h)
		}
		have[string(h)] = true
		nodes = append(nodes, repository.TreeEntry{ObjectType: repository.Tree, Hash: h, Name: string(h)})
		stack = append(stack, n.Parents...)
	}
	nodesTree, err := s.StoreTree(ctx, nodes)
	if err != nil {
		return nil, err
	}
	headBlob, err := s.StoreData(ctx, []byte(string(head)+"\n"))
	if err != nil {
		return nil, err
	}
	entries = setEntry(entries, repository.TreeEntry{ObjectType: repository.Blob, Hash: headBlob, Name: boardHeadName})
	return setEntry(entries, repository.TreeEntry{ObjectType: repository.Tree, Hash: nodesTree, Name: boardNodesName}), nil
}

// boardWithout drops ns/key's folder, and any shard or namespace tree left empty;
// changed is false when there was nothing to drop.
func boardWithout(ctx context.Context, s objectStore, root repository.Hash, ns, key string) (next repository.Hash, changed bool, err error) {
	p, err := entityPath(ns, key)
	if err != nil {
		return "", false, err
	}
	parts := strings.Split(p, "/")
	next, err = editTree(ctx, s, root, parts[:2], func(entries []repository.TreeEntry) ([]repository.TreeEntry, error) {
		if indexOf(entries, key) >= 0 {
			changed = true
		}
		return setEntry(entries, repository.TreeEntry{Name: key}), nil
	})
	if err != nil || !changed {
		return root, false, err
	}
	return next, true, nil
}
