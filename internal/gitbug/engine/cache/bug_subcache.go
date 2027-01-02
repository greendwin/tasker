package cache

import (
	"context"
	"errors"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// sharedBug is the single loaded copy of a bug, see sharedEntity.
type sharedBug = sharedEntity[*bug.Snapshot, bug.Operation]

func newSharedBug(b *bug.Bug) *sharedBug {
	return &sharedBug{Tracked: b}
}

type RepoCacheBug struct {
	*SubCache[*sharedBug, *BugCache]
}

func NewRepoCacheBug(repo repository.Repo,
	resolvers func() entity.Resolvers,
	getUserIdentity getUserIdentityFunc) *RepoCacheBug {

	makeView := func(shared *sharedBug, onCommit func()) *BugCache {
		return newBugCache(shared, repo, resolvers, getUserIdentity, onCommit)
	}

	actions := Actions[*sharedBug]{
		ReadWithResolver: func(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers, id entity.Id) (*sharedBug, error) {
			b, err := bug.ReadWithResolver(ctx, repo, resolvers, id)
			if err != nil {
				return nil, err
			}
			return newSharedBug(b), nil
		},
		Refresh: func(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers, shared *sharedBug) (*sharedBug, error) {
			return shared, shared.Repair(ctx, repo, resolvers)
		},
		Remove:       bug.Remove,
		RemoveAll:    bug.RemoveAll,
		MergeAll:     bug.MergeAll,
		EnsureClocks: bug.EnsureClocks,
	}

	sc := NewSubCache[*sharedBug, *BugCache](
		repo, resolvers, getUserIdentity,
		makeView, actions,
		bug.Typename, bug.Namespace,
		defaultMaxLoadedBugs,
	)

	return &RepoCacheBug{SubCache: sc}
}

// ResolveComment search for a Bug/Comment combination matching the merged
// bug/comment Id prefix. Returns the Bug containing the Comment and the Comment's
// Id.
func (c *RepoCacheBug) ResolveComment(ctx context.Context, prefix string) (*BugCache, entity.CombinedId, error) {
	bugPrefix, _ := entity.SeparateIds(prefix)
	bugCandidate := c.idsWithPrefix(bugPrefix)

	matchingBugIds := make([]entity.Id, 0, 5)
	matchingCommentId := entity.UnsetCombinedId
	var matchingBug *BugCache

	// search for matching comments
	// searching every bug candidate allow for some collision with the bug prefix only,
	// before being refined with the full comment prefix
	for _, bugId := range bugCandidate {
		b, err := c.Resolve(ctx, bugId)
		if err != nil {
			return nil, entity.UnsetCombinedId, err
		}

		for _, comment := range b.Snapshot().Comments {
			if comment.CombinedId().HasPrefix(prefix) {
				matchingBugIds = append(matchingBugIds, bugId)
				matchingBug = b
				matchingCommentId = comment.CombinedId()
			}
		}
	}

	if len(matchingBugIds) > 1 {
		return nil, entity.UnsetCombinedId, entity.NewErrMultipleMatch("bug/comment", matchingBugIds)
	} else if len(matchingBugIds) == 0 {
		return nil, entity.UnsetCombinedId, errors.New("comment doesn't exist")
	}

	return matchingBug, matchingCommentId, nil
}

// New create a new bug
// The creation is staged, like any operation: Commit writes the new bug in the
// repository.
func (c *RepoCacheBug) New(ctx context.Context, title string, message string) (*BugCache, *bug.CreateOperation, error) {
	return c.NewWithFiles(ctx, title, message, nil)
}

// NewWithFiles create a new bug with attached files for the message
// The creation is staged, like any operation: Commit writes the new bug in the
// repository.
func (c *RepoCacheBug) NewWithFiles(ctx context.Context, title string, message string, files []repository.Hash) (*BugCache, *bug.CreateOperation, error) {
	author, err := c.getUserIdentity(ctx)
	if err != nil {
		return nil, nil, err
	}

	return c.NewRaw(author, time.Now().Unix(), title, message, files, nil)
}

// NewRaw create a new bug with attached files for the message, as
// well as metadata for the Create operation.
// The creation is staged, like any operation: Commit writes the new bug in the
// repository. Until then, the bug is only known to the returned view.
func (c *RepoCacheBug) NewRaw(author identity.Interface, unixTime int64, title string, message string, files []repository.Hash, metadata map[string]string) (*BugCache, *bug.CreateOperation, error) {
	op := bug.NewCreateOp(author, unixTime, title, message, files)
	for key, val := range metadata {
		op.SetMetadata(key, val)
	}
	if err := op.Validate(); err != nil {
		return nil, nil, err
	}

	cached := c.newView(newSharedBug(bug.NewBug()))
	cached.Append(op)
	return cached, op, nil
}
