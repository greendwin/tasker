// This file holds tasker's writes: creating a task, changing its labels, and
// opening or closing it.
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
	"fmt"

	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
)

// Create adds a new task with the given title, description and labels, and
// returns its entity id. The task and its labels are written together, in one
// commit.
func (r *Repo) Create(title, message string, labels []string) (string, error) {
	if _, err := r.Identity(); err != nil {
		return "", err
	}

	ctx := context.Background()

	// New only stages the creation; the task exists once it is committed.
	cached, _, err := r.cache.Bugs().New(ctx, title, message)
	if err != nil {
		return "", fmt.Errorf("tasker: creating task: %w", err)
	}
	if len(labels) > 0 {
		if _, err := cached.ForceChangeLabels(ctx, labels, nil); err != nil {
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
// wants gone without knowing which of them the task actually has.
func (r *Repo) SetLabels(id string, add, remove []string) error {
	if len(add) == 0 && len(remove) == 0 {
		return nil
	}
	if _, err := r.Identity(); err != nil {
		return err
	}

	ctx := context.Background()

	cached, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	if err != nil {
		return fmt.Errorf("tasker: reading task %s: %w", id, err)
	}

	// git-bug appends a ForceChangeLabels operation whatever it says, without
	// comparing it to the labels the task has, so the comparison is made here.
	held := make(map[string]bool)
	for _, label := range cached.Snapshot().Labels {
		held[label.String()] = true
	}
	add = labelsWhere(add, func(l string) bool { return !held[l] })
	remove = labelsWhere(remove, func(l string) bool { return held[l] })
	if len(add) == 0 && len(remove) == 0 {
		return nil
	}

	if _, err := cached.ForceChangeLabels(ctx, add, remove); err != nil {
		return fmt.Errorf("tasker: labelling task %s: %w", id, err)
	}
	if err := cached.Commit(ctx); err != nil {
		return fmt.Errorf("tasker: writing the labels of task %s: %w", id, err)
	}
	return nil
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
	if _, err := r.Identity(); err != nil {
		return err
	}

	ctx := context.Background()

	cached, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	if err != nil {
		return fmt.Errorf("tasker: reading task %s: %w", id, err)
	}
	if (cached.Snapshot().Status == common.ClosedStatus) == closed {
		return nil
	}

	if closed {
		_, err = cached.Close(ctx)
	} else {
		_, err = cached.Open(ctx)
	}
	if err != nil {
		return fmt.Errorf("tasker: changing the state of task %s: %w", id, err)
	}
	if err := cached.Commit(ctx); err != nil {
		return fmt.Errorf("tasker: writing the state of task %s: %w", id, err)
	}
	return nil
}
