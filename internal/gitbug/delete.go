package gitbug

import (
	"context"
	"errors"
	"fmt"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/interrupt"
)

// bugsNamespace is where git-bug keeps its bug refs: refs/bugs/<id> locally,
// refs/remotes/<remote>/bugs/<id> for what a remote is known to hold.
const bugsNamespace = "bugs"

// Pushed reports whether a remote is known to hold the task: whether any
// configured remote has a tracking ref for it. Tracking refs are what the
// last fetch or push left on the tracking board, so a push that git did not
// record (a plain `git push` with no fetch back) is not seen.
func (r *Repo) Pushed(id string) (bool, error) {
	ctx := context.Background()
	remotes, err := r.git.GetRemotes()
	if err != nil {
		return false, fmt.Errorf("tasker: listing remotes: %w", err)
	}
	for remote := range remotes {
		_, err := r.git.ResolveTrackingRef(ctx, remote, bugsNamespace, id)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, repository.ErrNotFound) {
			return false, fmt.Errorf("tasker: reading %s's ref for task %s: %w", remote, id, err)
		}
	}
	return false, nil
}

// Remove deletes the task from this clone: its ref, and its tracking refs
// for every remote. It is not a write other clones will ever see. Ctrl+C is
// held while it runs.
func (r *Repo) Remove(id string) error {
	defer interrupt.Hold()()
	if err := r.cache.Bugs().Remove(context.Background(), id); err != nil {
		return fmt.Errorf("tasker: removing task %s: %w", id, err)
	}
	return nil
}
