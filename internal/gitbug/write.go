// This file holds tasker's writes: creating a task, changing its labels,
// opening or closing it, and rewriting its title or description.
//
// Creation is one commit, not two. git-bug's create API takes a title, a
// message, files and operation metadata, with no label argument — but a
// cached entity stages its operations and writes them when Commit is called,
// so the create operation and the LabelChangeOperation that carries the
// alias, order, parent and category are appended to the same new entity and
// committed together. The entity's id is the id of its first operation, so
// grouping the two into one commit does not change it. The alternative, a
// create commit followed by a label commit, is observably the same board —
// except when the second write fails, which would leave a task with no alias,
// no order and no parent. That failure mode is what this shape removes.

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

	"github.com/greendwin/tasker/internal/interrupt"
)

// Create adds a new task with the given title, description and labels, and
// returns its entity id. The task and its labels are written together, in one
// commit. Ctrl+C is held while it runs, as in every write below.
func (r *Repo) Create(title, message string, labels []string) (string, error) {
	defer interrupt.Hold()()
	author, err := r.author()
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()

	ctx := context.Background()

	// NewRaw only stages the creation; the task exists once it is committed.
	cached, _, err := r.cache.Bugs().NewRaw(author, now, title, message, nil, nil)
	if err != nil {
		return "", fmt.Errorf("tasker: creating task: %w", err)
	}
	if len(labels) > 0 {
		if _, err := cached.ForceChangeLabelsRaw(author, now, labels, nil, nil); err != nil {
			return "", fmt.Errorf("tasker: labelling the new task: %w", err)
		}
	}
	if err := cached.Commit(ctx); err != nil {
		return "", fmt.Errorf("tasker: writing the new task: %w", err)
	}
	return cached.Id().String(), nil
}

// SetLabels adds and removes labels on one task in a single operation.
//
// It is deliberately forgiving: adding a label the task already carries, or
// removing one it does not, leaves the label set as it was rather than
// failing, so a caller never has to read a task's labels before setting one.
// A change with no effect at all writes nothing — not even an operation that
// records nothing, which git-bug would otherwise append and keep in the
// entity's timeline for good. That is what lets a caller name every label it
// wants gone without knowing which of them the task actually has. A label named
// on both sides stays on the task.
func (r *Repo) SetLabels(id string, add, remove []string) error {
	if len(add) == 0 && len(remove) == 0 {
		return nil
	}
	defer interrupt.Hold()()
	author, err := r.author()
	if err != nil {
		return err
	}

	ctx := context.Background()

	cached, now, err := r.toWrite(ctx, id)
	if err != nil {
		return err
	}

	add, remove = netLabels(now, add, remove)
	if len(add) == 0 && len(remove) == 0 {
		return nil
	}

	if _, err := cached.ForceChangeLabelsRaw(author, time.Now().Unix(), add, remove, nil); err != nil {
		return fmt.Errorf("tasker: labelling task %s: %w", id, err)
	}
	if err := commitPaced(ctx, cached); err != nil {
		return fmt.Errorf("tasker: writing the labels of task %s: %w", id, err)
	}
	return nil
}

// netLabels is what of add and remove changes the labels the task has now.
// git-bug appends a ForceChangeLabels operation whatever it says, without that
// comparison, and adds before it removes, so that a label named on both sides
// would be lost.
func netLabels(now *bug.Snapshot, add, remove []string) (netAdd, netRemove []string) {
	held := make(map[string]bool)
	for _, label := range now.Labels {
		held[label.String()] = true
	}
	adding := make(map[string]bool)
	for _, label := range add {
		adding[label] = true
	}
	return labelsWhere(add, func(l string) bool { return !held[l] }),
		labelsWhere(remove, func(l string) bool { return held[l] && !adding[l] })
}

// labelsWhere is the labels of in that keep holds, preserving their order.
func labelsWhere(in []string, keep func(string) bool) []string {
	var out []string
	for _, label := range in {
		if keep(label) {
			out = append(out, label)
		}
	}
	return out
}

// SetClosed opens or closes one task.
//
// It is as forgiving as SetLabels: asking for the state the task is already in
// writes nothing, rather than appending an operation that changes nothing, so a
// caller never has to read a task before setting its state. A task's status is
// this state plus a t:status: label, which is why the two writes are separate
// calls — see task.DeriveStatus.
func (r *Repo) SetClosed(id string, closed bool) error {
	return r.change(id, "state", func(cached *cache.BugCache, now *bug.Snapshot, author identity.Interface, at int64) (bool, error) {
		if (now.Status == common.ClosedStatus) == closed {
			return false, nil
		}
		var err error
		if closed {
			_, err = cached.CloseRaw(author, at, nil)
		} else {
			_, err = cached.OpenRaw(author, at, nil)
		}
		if err != nil {
			return false, err
		}
		return true, nil
	})
}

// SetTitle renames one task.
func (r *Repo) SetTitle(id, title string) error {
	return r.change(id, "title", func(cached *cache.BugCache, now *bug.Snapshot, author identity.Interface, at int64) (bool, error) {
		if now.Title == title {
			return false, nil
		}
		if _, err := cached.SetTitleRaw(author, at, title, nil); err != nil {
			return false, err
		}
		return true, nil
	})
}

// SetDescription rewrites one task's description.
//
// A description is the message of the create operation — git-bug's
// first-comment convention, the same place Create's message argument lands — so
// editing it keeps the description's own edit history and shows up as the body
// of the bug in any other git-bug client. It is emphatically not a new comment:
// a task whose description has been rewritten still has none.
func (r *Repo) SetDescription(id, body string) error {
	return r.change(id, "description", func(cached *cache.BugCache, now *bug.Snapshot, author identity.Interface, at int64) (bool, error) {
		if comments := now.Comments; len(comments) > 0 && comments[0].Message == body {
			return false, nil
		}
		if _, _, err := cached.EditCreateCommentRaw(author, at, body, nil); err != nil {
			return false, err
		}
		return true, nil
	})
}

// AddComment appends a comment to one task. It is a new git-bug comment after
// the first, which is the description, so Task.Comments reads it back. It
// always writes: two identical comments are two comments.
func (r *Repo) AddComment(id, body string) error {
	return r.change(id, "comment", func(cached *cache.BugCache, _ *bug.Snapshot, author identity.Interface, at int64) (bool, error) {
		if _, _, err := cached.AddCommentRaw(author, at, body, nil, nil); err != nil {
			return false, err
		}
		return true, nil
	})
}

// toWrite is the cache's copy of a task, to stage a write on, and the task's
// state now, to compare the write with: the copy can be behind another
// process. A commit through it lands on top of what that process wrote.
func (r *Repo) toWrite(ctx context.Context, id string) (*cache.BugCache, *bug.Snapshot, error) {
	fail := func(err error) (*cache.BugCache, *bug.Snapshot, error) {
		return nil, nil, fmt.Errorf("tasker: reading task %s: %w", id, err)
	}
	cached, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	if err != nil {
		return fail(err)
	}
	head, err := r.git.ResolveRef(ctx, bugsNamespace, id)
	if errors.Is(err, repository.ErrNotFound) {
		return fail(errVanished)
	}
	if err != nil {
		return fail(err)
	}
	now, _, err := r.taskAt(ctx, entity.Id(id), head)
	if err != nil {
		return fail(err)
	}
	return cached, now, nil
}

// change applies one edit to a task and commits it. apply compares the edit
// with now, the task's state, stages it on cached, authored by author at the
// time at, and reports whether it had anything to do; an edit with no effect
// writes nothing at all — not even an operation recording that nothing
// happened, which git-bug would otherwise keep in the entity's timeline for
// good. what names the field being written, for the error a failure reads as.
func (r *Repo) change(id, what string, apply func(cached *cache.BugCache, now *bug.Snapshot, author identity.Interface, at int64) (bool, error)) error {
	defer interrupt.Hold()()
	author, err := r.author()
	if err != nil {
		return err
	}

	ctx := context.Background()

	cached, now, err := r.toWrite(ctx, id)
	if err != nil {
		return err
	}

	changed, err := apply(cached, now, author, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("tasker: changing the %s of task %s: %w", what, id, err)
	}
	if !changed {
		return nil
	}
	if err := commitPaced(ctx, cached); err != nil {
		return fmt.Errorf("tasker: writing the %s of task %s: %w", what, id, err)
	}
	return nil
}

// pacedCommitRetries bounds the rounds commitPaced waits out another writer.
const pacedCommitRetries = 10

// commitPaced commits cached's staged operations. git-bug's cache retries a
// commit another writer of the same task got in first a few times, back to
// back, which a writer in a tight loop can win every time; commitPaced waits
// a growing random while between such rounds, so both writers land. A failed
// commit keeps its staged operations, so each round commits them again on
// top of what the other writer left.
func commitPaced(ctx context.Context, cached *cache.BugCache) error {
	for round := 0; ; round++ {
		err := cached.Commit(ctx)
		if !errors.Is(err, repository.ErrRefChanged) || round == pacedCommitRetries {
			return err
		}
		if err := backoff(ctx, round+1); err != nil {
			return err
		}
	}
}
