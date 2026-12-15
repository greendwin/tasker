// This file converts the old storage into a board tree: each git-bug commit
// of an old entity becomes one node (see node.go), and every entity's folder
// goes into one board tree (see boardtree.go). Node and tree hashes come from
// content alone, so the same old history gives the same board tree anywhere.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/git-bug/git-bug/repository"
)

var ErrSignedHistory = errors.New("tasker: the old storage holds signed commits, which the board cannot keep")

// SignedError names every entity whose old history holds a signed commit.
type SignedError struct {
	IDs []string // <namespace>/<id>, such as bugs/1a2b…; sorted
}

func (e *SignedError) Error() string {
	return ErrSignedHistory.Error() + ": " + strings.Join(e.IDs, ", ")
}

func (e *SignedError) Unwrap() error { return ErrSignedHistory }

// oldNamespaces are the old storage's entity namespaces, in conversion order.
var oldNamespaces = []string{bugsNamespace, "identities"}

// oldHeads is the old storage's heads: namespace → key → commit.
type oldHeads map[string]map[string]repository.Hash

// oldHeadsOf reads the old heads under refs/<prefix><ns>: prefix "" for the
// local refs, "remotes/<r>/" for remote r's tracking refs.
func oldHeadsOf(ctx context.Context, git *repository.GoGitRepo, prefix string) (oldHeads, error) {
	heads := oldHeads{}
	for _, ns := range oldNamespaces {
		refs, err := git.ListRefs(ctx, prefix+ns)
		if err != nil {
			return nil, fmt.Errorf("tasker: listing refs/%s%s: %w", prefix, ns, err)
		}
		heads[ns] = refs
	}
	return heads, nil
}

// convert writes the nodes of heads, as convertNodes does, and returns the
// board tree holding every entity of heads, with its head at the node of its
// commit.
//
// The signature check covers only the commits this call walks: a later call
// sharing nodes skips the commits already converted. So the caller runs
// convert for every head set (the local one and each remote's tracking set)
// before it writes any ref, so that a signed commit reachable only from
// tracking refs is refused with nothing written.
func convert(ctx context.Context, git *repository.GoGitRepo, gitDir string, heads oldHeads, nodes map[repository.Hash]repository.Hash) (repository.Hash, error) {
	if err := convertNodes(ctx, git, gitDir, heads, nodes); err != nil {
		return "", err
	}
	root := repository.Hash("")
	for _, ns := range sortedKeys(heads) {
		for _, key := range sortedKeys(heads[ns]) {
			var err error
			if root, err = boardWithHead(ctx, git, root, ns, key, nodes[heads[ns][key]]); err != nil {
				return "", fmt.Errorf("tasker: converting %s/%s: %w", ns, key, err)
			}
		}
	}
	if root == "" {
		return git.StoreTree(ctx, nil)
	}
	return root, nil
}

// convertNodes writes a node for every commit of heads not yet in nodes (old
// commit → node, filled in here and shared between calls). It reads every
// history before it writes anything, and returns a *SignedError, writing
// nothing, when any commit read carries a signature: PGP, or one git-bug
// cannot read as PGP armor (SSH, x509), which gitDir's raw commit header
// shows.
func convertNodes(ctx context.Context, git *repository.GoGitRepo, gitDir string, heads oldHeads, nodes map[repository.Hash]repository.Hash) error {
	type entityWalk struct {
		ns, key string
		commits []repository.Commit // parents first
	}
	var walks []entityWalk
	var signed []string
	for _, ns := range sortedKeys(heads) {
		for _, key := range sortedKeys(heads[ns]) {
			commits, sig, err := walkOld(ctx, git, gitDir, heads[ns][key], nodes)
			if err != nil {
				return fmt.Errorf("tasker: reading the history of %s/%s: %w", ns, key, err)
			}
			if sig {
				signed = append(signed, ns+"/"+key)
			}
			walks = append(walks, entityWalk{ns: ns, key: key, commits: commits})
		}
	}
	if len(signed) > 0 {
		slices.Sort(signed)
		return &SignedError{IDs: signed}
	}

	for _, w := range walks {
		for _, c := range w.commits {
			if _, done := nodes[c.Hash]; done {
				continue
			}
			var parents []repository.Hash
			for _, p := range c.Parents {
				parents = append(parents, nodes[p])
			}
			h, err := storeNode(ctx, git, node{Data: c.TreeHash, Parents: parents})
			if err != nil {
				return fmt.Errorf("tasker: converting %s/%s: %w", w.ns, w.key, err)
			}
			nodes[c.Hash] = h
		}
	}
	return nil
}

// walkOld lists the commits of head's history not in done, parents first: an
// iterative post-order from head, visiting a commit's parents in its own
// order. signed reports whether any of them carries a signature. A commit
// git-bug cannot read is looked at raw in gitDir: if it is signed, the walk
// does not go past it, since the history is refused anyway.
func walkOld(ctx context.Context, git *repository.GoGitRepo, gitDir string, head repository.Hash, done map[repository.Hash]repository.Hash) (order []repository.Commit, signed bool, err error) {
	type frame struct {
		c    repository.Commit
		next int
	}
	visited := map[repository.Hash]bool{}
	var stack []frame
	enter := func(h repository.Hash) error {
		if _, ok := done[h]; ok || visited[h] {
			return nil
		}
		visited[h] = true
		c, err := git.ReadCommit(ctx, h)
		if err != nil {
			if sig, sigErr := commitSigned(gitDir, h); sigErr == nil && sig {
				signed = true
				return nil
			}
			return fmt.Errorf("commit %s: %w", h, err)
		}
		if c.Signature != nil {
			signed = true
		}
		stack = append(stack, frame{c: c})
		return nil
	}
	if err := enter(head); err != nil {
		return nil, false, err
	}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if top.next < len(top.c.Parents) {
			p := top.c.Parents[top.next]
			top.next++
			if err := enter(p); err != nil {
				return nil, false, err
			}
			continue
		}
		order = append(order, top.c)
		stack = stack[:len(stack)-1]
	}
	return order, signed, nil
}

// commitSigned reports whether commit h of gitDir carries a signature of any
// kind: a gpgsig or gpgsig-sha256 line in its header, the lines before the
// first blank one.
func commitSigned(gitDir string, h repository.Hash) (bool, error) {
	out, err := gitRun(gitDir, "", "cat-file", "commit", h.String())
	if err != nil {
		return false, fmt.Errorf("tasker: reading commit %s: %w", h, err)
	}
	header, _, _ := strings.Cut(out, "\n\n")
	for _, line := range strings.Split(header, "\n") {
		if strings.HasPrefix(line, "gpgsig ") || strings.HasPrefix(line, "gpgsig-sha256 ") {
			return true, nil
		}
	}
	return false, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
