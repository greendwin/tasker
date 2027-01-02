// This file holds the node codec: a node is a git tree standing in for one
// git-bug commit, so board storage can keep git-bug's entity history without
// commits. A node tree holds:
//
//	tasker-node  blob "1\n"; marks the tree as a node and names the format
//	data         tree; the commit's own tree (ops, etc.)
//	parents      blob; one lowercase hex hash per line; absent for a root
//	signature    blob; only when the node is signed
package gitbug

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// objectStore is the part of git-bug's RepoData the board code writes through.
type objectStore interface {
	StoreData(ctx context.Context, data []byte) (repository.Hash, error)
	ReadData(ctx context.Context, hash repository.Hash) (io.ReadCloser, error)
	StoreTree(ctx context.Context, mapping []repository.TreeEntry) (repository.Hash, error)
	ReadTree(ctx context.Context, hash repository.Hash) ([]repository.TreeEntry, error)
}

type node struct {
	Data      repository.Hash
	Parents   []repository.Hash
	Signature []byte // nil when unsigned
}

const (
	nodeMarker    = "tasker-node"
	nodeVersion   = "1\n"
	nodeDataName  = "data"
	nodeParents   = "parents"
	nodeSignature = "signature"
)

var errUnknownNodeVersion = errors.New("tasker: node written by a newer tasker")

func storeNode(ctx context.Context, s objectStore, n node) (repository.Hash, error) {
	marker, err := s.StoreData(ctx, []byte(nodeVersion))
	if err != nil {
		return "", err
	}
	entries := []repository.TreeEntry{
		{ObjectType: repository.Blob, Hash: marker, Name: nodeMarker},
		{ObjectType: repository.Tree, Hash: n.Data, Name: nodeDataName},
	}
	if len(n.Parents) > 0 {
		var b strings.Builder
		for _, p := range n.Parents {
			b.WriteString(string(p))
			b.WriteByte('\n')
		}
		h, err := s.StoreData(ctx, []byte(b.String()))
		if err != nil {
			return "", err
		}
		entries = append(entries, repository.TreeEntry{ObjectType: repository.Blob, Hash: h, Name: nodeParents})
	}
	if n.Signature != nil {
		h, err := s.StoreData(ctx, n.Signature)
		if err != nil {
			return "", err
		}
		entries = append(entries, repository.TreeEntry{ObjectType: repository.Blob, Hash: h, Name: nodeSignature})
	}
	return s.StoreTree(ctx, entries)
}

// readNode returns ok false, err nil when h is a tree without a marker, and
// errUnknownNodeVersion (wrapped, naming the version) when the marker is not "1\n".
func readNode(ctx context.Context, s objectStore, h repository.Hash) (n node, ok bool, err error) {
	entries, err := s.ReadTree(ctx, h)
	if err != nil {
		return node{}, false, err
	}
	return parseNode(ctx, s, h, entries)
}

// readDataTree reads a node's data tree, or any other tree as it is.
func readDataTree(ctx context.Context, s objectStore, h repository.Hash) ([]repository.TreeEntry, error) {
	entries, err := s.ReadTree(ctx, h)
	if err != nil {
		return nil, err
	}
	n, ok, err := parseNode(ctx, s, h, entries)
	if err != nil {
		return nil, err
	}
	if !ok {
		return entries, nil
	}
	return s.ReadTree(ctx, n.Data)
}

// parseNode is readNode for the tree h, whose entries are read already.
func parseNode(ctx context.Context, s objectStore, h repository.Hash, entries []repository.TreeEntry) (n node, ok bool, err error) {
	byName := make(map[string]repository.TreeEntry, len(entries))
	for _, e := range entries {
		byName[e.Name] = e
	}
	marker, found := byName[nodeMarker]
	if !found || marker.ObjectType != repository.Blob {
		return node{}, false, nil
	}
	version, err := readBlob(ctx, s, marker.Hash)
	if err != nil {
		return node{}, false, err
	}
	if string(version) != nodeVersion {
		return node{}, false, fmt.Errorf("%w: version %q", errUnknownNodeVersion, strings.TrimSpace(string(version)))
	}
	data, found := byName[nodeDataName]
	if !found || data.ObjectType != repository.Tree {
		return node{}, false, fmt.Errorf("tasker: node %s has no data tree", h)
	}
	n.Data = data.Hash
	if e, found := byName[nodeParents]; found {
		raw, err := readBlob(ctx, s, e.Hash)
		if err != nil {
			return node{}, false, err
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			if line == "" {
				continue
			}
			n.Parents = append(n.Parents, repository.Hash(line))
		}
	}
	if e, found := byName[nodeSignature]; found {
		if n.Signature, err = readBlob(ctx, s, e.Hash); err != nil {
			return node{}, false, err
		}
	}
	return n, true, nil
}

func readBlob(ctx context.Context, s objectStore, h repository.Hash) ([]byte, error) {
	rc, err := s.ReadData(ctx, h)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// nodeSignedData is the canonical bytes a node's signature covers.
func nodeSignedData(data repository.Hash, parents []repository.Hash) []byte {
	var b bytes.Buffer
	b.WriteString("tasker-node 1\ndata ")
	b.WriteString(string(data))
	b.WriteByte('\n')
	for _, p := range parents {
		b.WriteString("parent ")
		b.WriteString(string(p))
		b.WriteByte('\n')
	}
	return b.Bytes()
}
