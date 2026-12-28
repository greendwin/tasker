// This file holds boardStorage, git-bug's RepoData over the board: git-bug's
// commits become node trees (see node.go), and its refs become head blobs in
// the board tree (see boardtree.go), so one write moves refs/tasker/data by one
// board commit and no per-entity ref is ever created.
package gitbug

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/git-bug/git-bug/repository"
)

// boardRetries bounds the rounds of a write racing other writers of the board.
// A slow writer can lose many rounds in a row to a fast one; with backoff's
// waits this many take a few seconds.
const boardRetries = 100

var errBoardBusy = errors.New("tasker: the board kept changing during this write; try again")

type boardStorage struct {
	objects *repository.GoGitRepo
	ref     *boardRef

	// mu guards cur, the open command scope, nil outside one (see scope.go).
	mu  sync.Mutex
	cur *scope
	// loaded is LoadedTip, also under mu.
	loaded repository.Hash
	// last is the commits the scope closed last made, also under mu.
	last []string
	// squashedFrom and squashedTo are what Squashed returns, also under mu.
	squashedFrom, squashedTo repository.Hash
	// newer and hiddenKeys are what unreadable.go knows, also under mu.
	newer      map[repository.Hash]bool
	hiddenKeys map[string][]string
}

var _ repository.RepoData = (*boardStorage)(nil)

func newBoardStorage(objects *repository.GoGitRepo, ref *boardRef) *boardStorage {
	s := &boardStorage{objects: objects, ref: ref}
	// A tip that cannot be read stays "", which matches no board: a reader
	// then loads it again.
	s.loaded, _, _ = ref.tip(context.Background())
	return s
}

// move moves the board ref from old to next, this storage's own commit, and
// keeps loaded at the tip when that is where old was.
func (s *boardStorage) move(ctx context.Context, old, next repository.Hash) error {
	if err := s.ref.move(ctx, old, next); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded == old {
		s.loaded = next
	}
	return nil
}

// loadedTip is loaded, read under the lock.
func (s *boardStorage) loadedTip() repository.Hash {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loaded
}

func (s *boardStorage) StoreData(ctx context.Context, data []byte) (repository.Hash, error) {
	return s.objects.StoreData(ctx, data)
}

func (s *boardStorage) ReadData(ctx context.Context, hash repository.Hash) (io.ReadCloser, error) {
	return s.objects.ReadData(ctx, hash)
}

func (s *boardStorage) StoreTree(ctx context.Context, mapping []repository.TreeEntry) (repository.Hash, error) {
	return s.objects.StoreTree(ctx, mapping)
}

// ReadTree reads a node's data tree, or any other tree as it is.
func (s *boardStorage) ReadTree(ctx context.Context, hash repository.Hash) ([]repository.TreeEntry, error) {
	n, ok, err := readNode(ctx, s.objects, hash)
	if err != nil {
		return nil, err
	}
	if !ok {
		return s.objects.ReadTree(ctx, hash)
	}
	return s.objects.ReadTree(ctx, n.Data)
}

func (s *boardStorage) StoreCommit(ctx context.Context, treeHash repository.Hash, parents ...repository.Hash) (repository.Hash, error) {
	return s.StoreSignedCommit(ctx, treeHash, nil, parents...)
}

// StoreSignedCommit stores a node; with a key, it carries a binary detached
// signature of nodeSignedData.
func (s *boardStorage) StoreSignedCommit(ctx context.Context, treeHash repository.Hash, signKey *openpgp.Entity, parents ...repository.Hash) (repository.Hash, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	n := node{Data: treeHash, Parents: parents}
	if signKey != nil {
		var sig bytes.Buffer
		if err := openpgp.DetachSign(&sig, signKey, bytes.NewReader(nodeSignedData(treeHash, parents)), nil); err != nil {
			return "", err
		}
		n.Signature = sig.Bytes()
	}
	return storeNode(ctx, s.objects, n)
}

// ReadCommit reads a node; anything else is repository.ErrNotFound.
func (s *boardStorage) ReadCommit(ctx context.Context, hash repository.Hash) (repository.Commit, error) {
	n, ok, err := readNode(ctx, s.objects, hash)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return repository.Commit{}, err
		}
		// ReadTree answers a blob with a plain error; a blob is not a commit.
		// git-bug's GoGitRepo cannot tell an object's type, so the type is
		// learned here, after the read failed, rather than by a probe before
		// it that every node read would pay for.
		if rc, rerr := s.objects.ReadData(ctx, hash); rerr == nil {
			_ = rc.Close()
			return repository.Commit{}, repository.ErrNotFound
		}
		return repository.Commit{}, err
	}
	if !ok {
		return repository.Commit{}, repository.ErrNotFound
	}
	c := repository.Commit{Hash: hash, Parents: n.Parents, TreeHash: n.Data}
	if n.Signature != nil {
		c.SignedData = bytes.NewReader(nodeSignedData(n.Data, n.Parents))
		c.Signature = bytes.NewReader(n.Signature)
	}
	return c, nil
}

// ListCommits returns hash and its ancestors, oldest first, in the order of
// GoGitRepo.ListCommits: a depth-first walk of the parents, reversed.
func (s *boardStorage) ListCommits(ctx context.Context, hash repository.Hash) ([]repository.Hash, error) {
	var result []repository.Hash
	stack := []repository.Hash{hash}
	visited := map[repository.Hash]bool{}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if visited[h] {
			continue
		}
		visited[h] = true
		result = append(result, h)
		c, err := s.ReadCommit(ctx, h)
		if err != nil {
			return nil, err
		}
		stack = append(stack, c.Parents...)
	}
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	return result, nil
}

func (s *boardStorage) ListRefs(ctx context.Context, namespace string) (map[string]repository.Hash, error) {
	_, root, err := s.ref.tip(ctx)
	if err != nil {
		return nil, err
	}
	heads, err := boardHeads(ctx, s.objects, s.ref.name(), root, namespace)
	if err != nil {
		return nil, err
	}
	return s.visible(ctx, namespace, heads), nil
}

func (s *boardStorage) ResolveRef(ctx context.Context, namespace string, key string) (repository.Hash, error) {
	_, root, err := s.ref.tip(ctx)
	if err != nil {
		return "", err
	}
	head, err := boardHead(ctx, s.objects, s.ref.name(), root, namespace, key)
	if err != nil {
		return "", err
	}
	if head == "" || s.isNewer(ctx, head) {
		return "", repository.ErrNotFound
	}
	return head, nil
}

// UpdateRef points namespace/key at commit if it is at old ("" for absent),
// as one board commit.
func (s *boardStorage) UpdateRef(ctx context.Context, namespace string, key string, old repository.Hash, commit repository.Hash) error {
	return s.writeBoard(ctx, fixedMessage(boardMessage(namespace, key)), func(root repository.Hash) (repository.Hash, bool, error) {
		head, err := boardHead(ctx, s.objects, s.ref.name(), root, namespace, key)
		if err != nil {
			return "", false, err
		}
		if head != old {
			return "", false, repository.ErrRefChanged
		}
		next, err := boardWithHead(ctx, s.objects, root, namespace, key, commit)
		return next, true, err
	})
}

// RemoveRef drops namespace/key from the board; nothing is written when it
// is not there.
func (s *boardStorage) RemoveRef(ctx context.Context, namespace string, key string) error {
	return s.writeBoard(ctx, fixedMessage(boardMessage(namespace, key)), func(root repository.Hash) (repository.Hash, bool, error) {
		return boardWithout(ctx, s.objects, root, namespace, key)
	})
}

// removeRefAt is RemoveRef for a namespace/key that is at old;
// repository.ErrRefChanged when it is not.
func (s *boardStorage) removeRefAt(ctx context.Context, namespace, key string, old repository.Hash) error {
	return s.writeBoard(ctx, fixedMessage(boardMessage(namespace, key)), func(root repository.Hash) (repository.Hash, bool, error) {
		head, err := boardHead(ctx, s.objects, s.ref.name(), root, namespace, key)
		if err != nil {
			return "", false, err
		}
		if head != old {
			return "", false, repository.ErrRefChanged
		}
		return boardWithout(ctx, s.objects, root, namespace, key)
	})
}

// writeBoard commits edit's board tree on top of the tip, with the message
// that message returns after edit in the same round, and moves the board ref
// to it, starting over from the new tip when another writer moved it first,
// so edit sees every round's tip. edit returns changed false to write
// nothing. Inside a command scope the commit is authored by the
// scope's identity and recorded in the scope; outside one the identity is read
// from git config for this write.
func (s *boardStorage) writeBoard(ctx context.Context, message func() string,
	edit func(root repository.Hash) (next repository.Hash, changed bool, err error)) error {
	s.mu.Lock()
	cur := s.cur
	s.mu.Unlock()
	var who commitIdentity
	haveWho := false
	if cur != nil {
		who, haveWho = cur.who, true
	}
	for round := range boardRetries {
		if round > 0 {
			if err := backoff(ctx, round); err != nil {
				return err
			}
		}
		tip, root, err := s.ref.tip(ctx)
		if err != nil {
			return err
		}
		next, changed, err := edit(root)
		if err != nil || !changed {
			return err
		}
		// Outside a scope the author is read once, and only for a write
		// that has something to commit.
		if !haveWho {
			if who, err = readIdentity(s.ref.configDir); err != nil {
				return err
			}
			haveWho = true
		}
		commit, err := s.ref.commit(ctx, next, tip, message(), who)
		if err != nil {
			return err
		}
		if cur != nil {
			s.hold(cur)
		}
		err = s.move(ctx, tip, commit)
		if errors.Is(err, repository.ErrRefChanged) {
			continue
		}
		if err == nil && cur != nil {
			s.record(cur, scopeWrite{parent: tip, commit: commit})
		}
		if err == nil && cur == nil {
			// A failed collection is no failure of the write.
			_ = s.collect()
		}
		return err
	}
	return errBoardBusy
}

// fixedMessage is writeBoard's message for a write whose message is the same
// in every round.
func fixedMessage(message string) func() string {
	return func() string { return message }
}

// backoff waits a random while, longer each round, so that a writer losing
// the race to a faster one in a tight loop gets its turn.
func backoff(ctx context.Context, round int) error {
	limit := min(time.Millisecond<<min(round, 6), 50*time.Millisecond) // a larger shift would overflow
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(rand.N(limit) + time.Millisecond):
		return nil
	}
}

// A remote's board is tracked at refs/tasker/remotes/<remote>/data: what a
// later fetch or push leaves there is the board the remote is known to hold.

// trackingTree is the tree of remote's tracking board and the ref's name for
// error texts; the tree is "" when there is no such ref.
func (s *boardStorage) trackingTree(ctx context.Context, remote string) (repository.Hash, string, error) {
	ns := boardRefNamespace + "/remotes/" + remote
	name := "refs/" + ns + "/" + boardRefKey
	commit, err := s.ref.git.ResolveRef(ctx, ns, boardRefKey)
	if errors.Is(err, repository.ErrNotFound) {
		return "", name, nil
	}
	if err != nil {
		return "", name, fmt.Errorf("tasker: %s: %w", name, err)
	}
	c, err := s.ref.git.ReadCommit(ctx, commit)
	if err != nil {
		return "", name, fmt.Errorf("tasker: %s: %w", name, err)
	}
	return c.TreeHash, name, nil
}

func (s *boardStorage) ListTrackingRefs(ctx context.Context, remote string, namespace string) (map[string]repository.Hash, error) {
	root, name, err := s.trackingTree(ctx, remote)
	if err != nil {
		return nil, err
	}
	return boardHeads(ctx, s.objects, name, root, namespace)
}

func (s *boardStorage) ResolveTrackingRef(ctx context.Context, remote string, namespace string, key string) (repository.Hash, error) {
	root, name, err := s.trackingTree(ctx, remote)
	if err != nil {
		return "", err
	}
	head, err := boardHead(ctx, s.objects, name, root, namespace, key)
	if err != nil {
		return "", err
	}
	if head == "" {
		return "", repository.ErrNotFound
	}
	return head, nil
}

func (s *boardStorage) RemoveTrackingRef(ctx context.Context, remote string, namespace string, key string) error {
	return nil
}
