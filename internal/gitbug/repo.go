// Package gitbug wraps git-bug. It is the only package in tasker allowed to
// import github.com/git-bug/..., so that the rest of the tree talks about
// tasks, not entities, and the dependency can be changed in one place.
package gitbug

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/task"
)

// namespace is where git-bug keeps its on-disk index inside the git directory.
// Using git-bug's own namespace is what lets the git-bug CLI and tasker share
// data.
const namespace = "git-bug"

// Repo is an open handle on the task storage of one git repository.
type Repo struct {
	cache *cache.RepoCache
}

// Open discovers the git repository containing dir — searching dir and its
// parents — and opens the git-bug cache on top of it. The caller must Close
// the returned Repo.
func Open(dir string) (*Repo, error) {
	gitDir, err := repository.FindGitDir(dir)
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}

	repo, err := repository.OpenDefault(gitDir, namespace)
	if err != nil {
		return nil, fmt.Errorf("tasker: opening %s: %w", gitDir, err)
	}

	// A nil change source is what a one-shot command wants: the cache sees
	// every change made before it loaded, and does not watch for more.
	c, err := cache.NewRepoCacheNoEvents(repo, nil)
	if err != nil {
		_ = repo.Close()
		return nil, fmt.Errorf("tasker: loading the task cache of %s: %w", gitDir, err)
	}

	return &Repo{cache: c}, nil
}

// Close releases the cache and the underlying git repository.
func (r *Repo) Close() error {
	return r.cache.Close()
}

// Snapshots returns the current state of every task in the repository, ordered
// by id. The order carries no meaning beyond being stable: git-bug enumerates
// its cache in map order, and callers that want a meaningful order sort for
// themselves.
func (r *Repo) Snapshots() ([]task.Snapshot, error) {
	ctx := context.Background()

	ids := r.cache.Bugs().AllIds()
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	snaps := make([]task.Snapshot, 0, len(ids))
	for _, id := range ids {
		cached, err := r.cache.Bugs().Resolve(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("tasker: reading task %s: %w", id.Human(), err)
		}
		snaps = append(snaps, toTaskSnapshot(cached.Snapshot()))
	}
	return snaps, nil
}

// OperationCount returns the number of operations in one task's log: the
// create operation plus every label, title, description or state change
// written since. It exists for tests that need to assert that a command wrote
// exactly one operation against a task — internal/gitbug is the only package
// that can see the operation log, so the count cannot be taken anywhere
// else.
func (r *Repo) OperationCount(id string) (int, error) {
	ctx := context.Background()

	cached, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	if err != nil {
		return 0, fmt.Errorf("tasker: reading task %s: %w", id, err)
	}
	return len(cached.Snapshot().Operations), nil
}

// toTaskSnapshot maps a git-bug snapshot onto the storage-independent model.
// git-bug models the create message as the first comment; tasker models it as
// the description, so it is lifted out and not repeated in Comments.
func toTaskSnapshot(snap *bug.Snapshot) task.Snapshot {
	out := task.Snapshot{
		ID:        snap.Id().String(),
		Title:     snap.Title,
		Closed:    snap.Status == common.ClosedStatus,
		CreatedAt: snap.CreateTime,
	}

	out.Labels = labelsInAdditionOrder(snap)

	// A Comment does not expose its own timestamp; the matching timeline item
	// does, keyed by the same combined id.
	times := commentTimes(snap)
	for i, comment := range snap.Comments {
		if i == 0 {
			out.Description = comment.Message
			continue
		}
		out.Comments = append(out.Comments, task.Comment{
			Author: displayName(comment.Author),
			Body:   comment.Message,
			At:     times[comment.CombinedId()],
		})
	}

	return out
}

// labelsInAdditionOrder is snap's labels ordered by the operation that last
// added each of them, which is what task.Snapshot.Labels promises. git-bug
// keeps snap.Labels as a lexicographically sorted set, which says nothing
// about which of two writes of the same reserved field is the newer one;
// snap.Operations is the entity's operation DAG already linearised, which
// git-bug derives from the operations' Lamport clocks with the operation id
// as the tiebreak, so it is the same sequence on every machine that reads
// the same refs.
//
// A label is keyed by its *latest* addition, not its first, so a label
// removed and added again sorts where the re-addition put it. A label no
// operation added should not exist — the create operation carries no labels,
// so every label on an entity arrived through a LabelChangeOperation — but
// if one ever did it keeps its existing position ahead of every label an
// operation added, rather than being dropped from the snapshot entirely.
func labelsInAdditionOrder(snap *bug.Snapshot) []string {
	addedAt := make(map[string]int, len(snap.Labels))
	for i, op := range snap.Operations {
		change, ok := op.(*bug.LabelChangeOperation)
		if !ok {
			continue
		}
		for _, label := range change.Added {
			addedAt[label.String()] = i
		}
	}

	var labels []string
	for _, label := range snap.Labels {
		labels = append(labels, label.String())
	}
	sort.SliceStable(labels, func(i, j int) bool {
		ai, oki := addedAt[labels[i]]
		aj, okj := addedAt[labels[j]]
		if oki != okj {
			return okj
		}
		return ai < aj
	})
	return labels
}

func commentTimes(snap *bug.Snapshot) map[entity.CombinedId]time.Time {
	times := make(map[entity.CombinedId]time.Time, len(snap.Comments))
	// CommentTimelineItem is never in the timeline on its own: it is embedded by
	// value in the two items that carry a comment, so each concrete type has to
	// be named.
	for _, item := range snap.Timeline {
		switch it := item.(type) {
		case *bug.CreateTimelineItem:
			times[it.CombinedId()] = it.CreatedAt.Time()
		case *bug.AddCommentTimelineItem:
			times[it.CombinedId()] = it.CreatedAt.Time()
		}
	}
	return times
}

func displayName(author identity.Interface) string {
	if author == nil {
		return ""
	}
	return author.DisplayName()
}
