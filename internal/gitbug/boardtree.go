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
	"strings"

	"github.com/git-bug/git-bug/repository"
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
	heads := map[string]repository.Hash{}
	if root == "" {
		return heads, nil
	}
	rootEntries, err := s.ReadTree(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("tasker: %s: %w", ref, err)
	}
	i := indexOf(rootEntries, ns)
	if i < 0 {
		return heads, nil
	}
	shards, err := s.ReadTree(ctx, rootEntries[i].Hash)
	if err != nil {
		return nil, fmt.Errorf("tasker: %s: namespace %s: %w", ref, ns, err)
	}
	for _, shard := range shards {
		folders, err := s.ReadTree(ctx, shard.Hash)
		if err != nil {
			return nil, fmt.Errorf("tasker: %s: shard %s/%s: %w", ref, ns, shard.Name, err)
		}
		for _, folder := range folders {
			files, err := s.ReadTree(ctx, folder.Hash)
			if err != nil {
				return nil, entityErr(ref, ns, folder.Name, err)
			}
			j := indexOf(files, boardHeadName)
			if j < 0 {
				return nil, entityErr(ref, ns, folder.Name, errors.New("no head"))
			}
			head, err := readHead(ctx, s, ref, files[j].Hash, ns, folder.Name)
			if err != nil {
				return nil, err
			}
			heads[folder.Name] = head
		}
	}
	return heads, nil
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
	p, err := entityPath(ns, key)
	if err != nil {
		return "", err
	}
	return editTree(ctx, s, root, strings.Split(p, "/"), func(entries []repository.TreeEntry) ([]repository.TreeEntry, error) {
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
	})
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
