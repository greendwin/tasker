// This file holds the write that changes many tasks at once.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/cache"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/common"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// Change is what ChangeMany writes to one task: labels to add and to remove, as
// SetLabels takes them, then the state, when one of Close and Reopen is set.
type Change struct {
	ID            string
	Add, Remove   []string
	Close, Reopen bool
}

// ChangeMany writes changes to many tasks, each named once, in one board
// commit: either all of them land or none does. Each task still gets operations
// of its own, and a change with no effect writes none. A board commit per task
// would rewrite the trees above it every time, which takes minutes for a
// freshly imported board on Windows.
//
// It writes past the cache, which follows as it does another process's write.
// Ctrl+C is held only while the board moves: before that nothing has changed.
func (r *Repo) ChangeMany(changes []Change) error {
	return r.changeMany(r.board.objects, changes, "")
}

// ErrBoardMoved is the refusal of ChangeManyAt and DropFiles: someone wrote to
// the board since the caller read it.
var ErrBoardMoved = errors.New("tasker: the board was written to meanwhile")

// ChangeManyAt is ChangeMany while every ticket is as it was at the board
// commit board, and ErrBoardMoved, with nothing written, when one is not.
func (r *Repo) ChangeManyAt(board string, changes []Change) error {
	if len(changes) == 0 {
		return nil
	}
	c, err := r.board.ref.git.ReadCommit(context.Background(), repository.Hash(board))
	if err != nil {
		return fmt.Errorf("tasker: reading the board at %s: %w", board, err)
	}
	return r.changeMany(r.board.objects, changes, c.TreeHash)
}

// changeMany is ChangeMany building the board's folders in store; on, when not
// "", is the only board tree it writes on.
func (r *Repo) changeMany(store objectStore, changes []Change, on repository.Hash) error {
	if len(changes) == 0 {
		return nil
	}
	author, err := r.author()
	if err != nil {
		return err
	}
	ctx := context.Background()
	authors := entity.Resolvers{
		&identity.Identity{}: entity.NewCachedResolver(identity.NewSimpleResolver(r.git)),
	}
	// staged is, by task, the change made on top of the head from. A round
	// that lost to another writer changes only the tasks it wrote again.
	type stagedHead struct{ from, to repository.Hash }
	staged := make(map[string]stagedHead, len(changes))
	built := builtShards{}
	// seen is the shards of the last round: a task in one that is as it was
	// still has the head it was staged on.
	var seen map[string]repository.Hash

	var written []string
	message := func() string {
		if len(written) == 1 {
			return boardMessage(bugsNamespace, written[0])
		}
		return fmt.Sprintf("%s%d %s\n", boardMessagePrefix, len(written), bugsNamespace)
	}
	err = r.board.writeBoard(ctx, message, func(root repository.Hash) (repository.Hash, bool, error) {
		if on != "" && root != on {
			return "", false, ErrBoardMoved
		}
		shards, err := shardTrees(ctx, store, root, bugsNamespace)
		if err != nil {
			return "", false, fmt.Errorf("%s: %w", r.board.ref.name(), err)
		}
		next := make(map[string]repository.Hash, len(changes))
		for _, c := range changes {
			if s, ok := staged[c.ID]; ok && shards[c.ID[:2]] == seen[c.ID[:2]] {
				if s.to != s.from {
					next[c.ID] = s.to
				}
				continue
			}
			head, err := r.board.heads.head(ctx, root, bugsNamespace, c.ID)
			if err != nil {
				return "", false, err
			}
			if head == "" || r.board.isNewer(ctx, head) {
				return "", false, fmt.Errorf("reading task %s: %w", c.ID, errVanished)
			}
			s, ok := staged[c.ID]
			if !ok || s.from != head {
				s = stagedHead{from: head}
				if s.to, err = r.stage(ctx, author, authors, c, head); err != nil {
					return "", false, err
				}
				staged[c.ID] = s
			}
			if s.to != head {
				next[c.ID] = s.to
			}
		}
		seen = shards
		if len(next) == 0 {
			return "", false, nil
		}
		written = sortedKeys(next)
		tree, err := built.withHeads(ctx, store, root, bugsNamespace, next)
		if err != nil {
			return "", false, err
		}
		return tree, true, nil
	})
	if errors.Is(err, ErrBoardMoved) {
		return err
	}
	if err != nil {
		return fmt.Errorf("tasker: writing %d tasks: %w", len(changes), err)
	}
	return nil
}

// stage stores the operations c asks for on top of head, the task's head on the
// board, and returns the task's new head without moving the board to it; that
// is head itself when c changes nothing.
func (r *Repo) stage(ctx context.Context, author *cache.IdentityCache, authors entity.Resolvers, c Change, head repository.Hash) (repository.Hash, error) {
	repo := &stagingRepo{Repo: r.git, head: head}
	b, err := bug.ReadWithResolver(ctx, repo, authors, entity.Id(c.ID))
	if err != nil {
		return "", fmt.Errorf("reading task %s: %w", c.ID, err)
	}
	now, at := b.Compile(), time.Now().Unix()
	var ops []bug.Operation
	if add, remove := netLabels(now, c.Add, c.Remove); len(add) > 0 || len(remove) > 0 {
		ops = append(ops, bug.NewLabelChangeOperation(author, at, toLabels(add), toLabels(remove)))
	}
	switch closed := now.Status == common.ClosedStatus; {
	case c.Close && !closed:
		ops = append(ops, bug.NewSetStatusOp(author, at, common.ClosedStatus))
	case c.Reopen && closed:
		ops = append(ops, bug.NewSetStatusOp(author, at, common.OpenStatus))
	}
	if len(ops) == 0 {
		return head, nil
	}
	for _, op := range ops {
		if err := op.Validate(); err != nil {
			return "", fmt.Errorf("changing task %s: %w", c.ID, err)
		}
	}
	if err := b.CommitOperations(ctx, repo, ops); err != nil {
		return "", fmt.Errorf("writing task %s: %w", c.ID, err)
	}
	return repo.head, nil
}

func toLabels(names []string) []common.Label {
	labels := make([]common.Label, len(names))
	for i, name := range names {
		labels[i] = common.Label(name)
	}
	return labels
}

// stagingRepo is a repository in which one task is at head, and moving that
// task moves head and not the board.
type stagingRepo struct {
	repository.Repo
	head repository.Hash
}

func (s *stagingRepo) ResolveRef(context.Context, string, string) (repository.Hash, error) {
	return s.head, nil
}

func (s *stagingRepo) UpdateRef(_ context.Context, _, _ string, old, commit repository.Hash) error {
	if old != s.head {
		return repository.ErrRefChanged
	}
	s.head = commit
	return nil
}
