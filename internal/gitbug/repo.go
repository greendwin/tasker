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

// Create adds a new task with the given title and description, and returns its
// entity id.
func (r *Repo) Create(title, message string) (string, error) {
	if _, err := r.Identity(); err != nil {
		return "", err
	}

	ctx := context.Background()

	// New only stages the creation; the task exists once it is committed.
	cached, _, err := r.cache.Bugs().New(ctx, title, message)
	if err != nil {
		return "", fmt.Errorf("tasker: creating task: %w", err)
	}
	if err := cached.Commit(ctx); err != nil {
		return "", fmt.Errorf("tasker: writing the new task: %w", err)
	}
	return cached.Id().String(), nil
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

	for _, label := range snap.Labels {
		out.Labels = append(out.Labels, label.String())
	}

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
