// This file reads a command's commits back as a step: the net change they made
// to each task, and the tasks they created and removed, for the TUI to revert.
// It also holds the writes only a revert makes: bringing a removed task back,
// and removing or editing one unless someone has written to it since it was
// looked at.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/common"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/task"
)

// Step is what a command's commits did to the board.
type Step struct {
	// Changes are the net over all the commits, as the journal gives them;
	// none for a task that is off the board.
	Changes []task.TaskChange
	// Created are the tasks the commits put on the board, by id, the ones
	// they brought back among them.
	Created []string
	Removed []Removal
	// Missing are the other tasks the commits wrote to that cannot be read
	// on the board now: gone since, or not readable by this tasker. One the
	// commits created is only here while it is on the board.
	Missing []string
}

// Removal is a task a step took off the board, with the head it had.
type Removal struct{ ID, Head string }

// ReadStep reads the board commits, oldest first, as one step. A task one
// commit removes and a later one puts back is neither removed nor created,
// and so is one that they created and removed.
// A write it cannot read is not an error: its task is in Missing, unless the
// step removed it, and has no change, not even of the writes it can read.
func (r *Repo) ReadStep(commits []string) (Step, error) {
	ctx := context.Background()
	cs := make([]*journalCommit, len(commits))
	for i, h := range commits {
		cs[i] = &journalCommit{hash: h}
	}
	if err := r.journalPacks(cs); err != nil {
		return Step{}, fmt.Errorf("tasker: reading a step: %w", err)
	}
	var packs []journalPack
	for _, c := range cs {
		packs = append(packs, c.packs...)
	}
	j, err := r.newJournalReader(ctx)
	if err != nil {
		return Step{}, err
	}
	came, removed, err := r.cameAndWent(ctx, commits)
	if err != nil {
		return Step{}, err
	}
	step := Step{Removed: removed}
	for id, stayed := range came {
		if stayed {
			step.Created = append(step.Created, id)
		}
	}
	slices.Sort(step.Created)
	var undone []string // cannot be read, and nothing is missed: see Missing
	for _, p := range packs {
		if len(j.opsOf(p)) > 0 || slices.Contains(step.Missing, p.id) || slices.Contains(undone, p.id) ||
			slices.ContainsFunc(removed, func(r Removal) bool { return r.ID == p.id }) {
			continue
		}
		if _, ok := came[p.id]; ok {
			head, err := r.Head(p.id)
			if err != nil {
				return Step{}, err
			}
			if head == "" {
				undone = append(undone, p.id)
				continue
			}
		}
		step.Missing = append(step.Missing, p.id)
	}
	step.Changes = j.changes(slices.DeleteFunc(packs, func(p journalPack) bool {
		return slices.Contains(step.Missing, p.id)
	}))
	// The commit that brings a task back has all its operations.
	step.Changes = slices.DeleteFunc(step.Changes, func(c task.TaskChange) bool {
		return c.Created && !came[c.ID]
	})
	return step, nil
}

// cameAndWent is the tasks the commits put on the board, false for one they
// took off it again, and, by id, those they took off it for good: a head that
// only one of a commit and its parent has. The last head counts.
func (r *Repo) cameAndWent(ctx context.Context, commits []string) (came map[string]bool, removed []Removal, err error) {
	heads := map[string]repository.Hash{}
	came = map[string]bool{}
	for _, h := range commits {
		c, err := r.board.objects.ReadCommit(ctx, repository.Hash(h))
		if err != nil {
			return nil, nil, fmt.Errorf("tasker: board commit %s: %w", h, err)
		}
		var parent repository.Hash
		if len(c.Parents) > 0 {
			parent = c.Parents[0]
		}
		before, err := commitHeads(ctx, r.board.objects, parent)
		if err != nil {
			return nil, nil, err
		}
		after, err := commitHeads(ctx, r.board.objects, repository.Hash(h))
		if err != nil {
			return nil, nil, err
		}
		for id := range after {
			if _, ok := before[id]; ok {
				continue
			}
			if _, ok := heads[id]; ok {
				delete(heads, id)
			} else {
				came[id] = true
			}
		}
		for id, head := range before {
			if _, ok := after[id]; ok {
				continue
			}
			if came[id] {
				came[id] = false
			} else {
				heads[id] = head
			}
		}
	}
	for id, head := range heads {
		removed = append(removed, Removal{ID: id, Head: head.String()})
	}
	slices.SortFunc(removed, func(a, b Removal) int { return strings.Compare(a.ID, b.ID) })
	return came, removed, nil
}

// Head is the head the task has on the board, "" when it is not there.
func (r *Repo) Head(id string) (string, error) {
	ctx := context.Background()
	_, root, err := r.board.ref.tip(ctx)
	if err != nil {
		return "", err
	}
	head, err := r.board.heads.head(ctx, root, bugsNamespace, id)
	if err != nil {
		return "", fmt.Errorf("tasker: reading task %s: %w", id, err)
	}
	return head.String(), nil
}

// SnapshotAt is the task as it is at head, on the board or not.
func (r *Repo) SnapshotAt(id, head string) (task.Snapshot, error) {
	b, err := bug.Read(context.Background(), headRepo{r.git, id, repository.Hash(head)}, entity.Id(id))
	if err != nil {
		return task.Snapshot{}, fmt.Errorf("tasker: reading task %s: %w", id, err)
	}
	return toTaskSnapshot(b.Compile()), nil
}

// headRepo shows one task at a head, whatever the board has. A write to the
// task puts it on the board, if it is not there.
type headRepo struct {
	repository.Repo
	id   string
	head repository.Hash
}

func (h headRepo) ResolveRef(ctx context.Context, namespace, key string) (repository.Hash, error) {
	if namespace == bugsNamespace && key == h.id {
		return h.head, nil
	}
	return h.Repo.ResolveRef(ctx, namespace, key)
}

func (h headRepo) UpdateRef(ctx context.Context, namespace, key string, old, commit repository.Hash) error {
	if namespace == bugsNamespace && key == h.id && old == h.head {
		old = ""
	}
	return h.Repo.UpdateRef(ctx, namespace, key, old, commit)
}

// Restore brings a removed task back, with the head it had. Labels to add or
// remove are written in the same board commit, so the task is never on the
// board without them. It does nothing when the task is on the board.
func (r *Repo) Restore(id, head string, add, remove []string) error {
	defer interrupt.Hold()()
	err := r.restore(id, repository.Hash(head), add, remove)
	if errors.Is(err, repository.ErrRefChanged) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("tasker: restoring task %s: %w", id, err)
	}
	return nil
}

func (r *Repo) restore(id string, head repository.Hash, add, remove []string) error {
	ctx := context.Background()
	at := headRepo{r.git, id, head}
	if len(add) == 0 && len(remove) == 0 {
		return at.UpdateRef(ctx, bugsNamespace, id, head, head)
	}
	author, err := r.author()
	if err != nil {
		return err
	}
	b, err := bug.Read(ctx, at, entity.Id(id))
	if err != nil {
		return err
	}
	if _, err := bug.ForceChangeLabels(b, author, time.Now().Unix(), add, remove, nil); err != nil {
		return err
	}
	return b.Commit(ctx, at)
}

// ErrWrittenSince is the refusal of RemoveAt and EditIf: someone wrote to the
// task.
var ErrWrittenSince = errors.New("tasker: the task was written to meanwhile")

// RemoveAt is Remove for a task that is still at head, and ErrWrittenSince
// for one that is not. The cache is left to follow, as after another
// process's removal; the board is what is read.
func (r *Repo) RemoveAt(id, head string) error {
	defer interrupt.Hold()()
	err := r.board.removeRefAt(context.Background(), bugsNamespace, id, repository.Hash(head))
	if errors.Is(err, repository.ErrRefChanged) {
		return fmt.Errorf("%w: %s", ErrWrittenSince, entity.Id(id).Human())
	}
	if err != nil {
		return fmt.Errorf("tasker: removing task %s: %w", id, err)
	}
	return nil
}

// Edit is what EditIf writes to a task; a nil field stays as it is.
type Edit struct {
	Title, Description *string
	Add, Remove        []string // labels
	Closed             *bool
}

// EditIf makes the edit in one board commit if ok holds for the task as it is
// then, and is ErrWrittenSince if not. When another write to the task gets in
// between, ok judges the task again. What already reads as e says is not
// written. The cache is left to follow, as with RemoveAt.
func (r *Repo) EditIf(id string, e Edit, ok func(now task.Snapshot) bool) error {
	defer interrupt.Hold()()
	ctx := context.Background()
	for round := 0; ; round++ {
		err := r.editIf(ctx, id, e, ok)
		if errors.Is(err, ErrWrittenSince) {
			return err
		}
		if errors.Is(err, repository.ErrRefChanged) && round < pacedCommitRetries {
			err = backoff(ctx, round+1)
			if err == nil {
				continue
			}
		}
		if err != nil {
			return fmt.Errorf("tasker: changing task %s: %w", id, err)
		}
		return nil
	}
}

func (r *Repo) editIf(ctx context.Context, id string, e Edit, ok func(task.Snapshot) bool) error {
	head, err := r.git.ResolveRef(ctx, bugsNamespace, id)
	if errors.Is(err, repository.ErrNotFound) {
		return errVanished
	}
	if err != nil {
		return err
	}
	b, err := bug.Read(ctx, headRepo{r.git, id, head}, entity.Id(id))
	if err != nil {
		return err
	}
	now := b.Compile()
	if !ok(toTaskSnapshot(now)) {
		return fmt.Errorf("%w: %s", ErrWrittenSince, entity.Id(id).Human())
	}
	author, err := r.author()
	if err != nil {
		return err
	}

	at := time.Now().Unix()
	if e.Title != nil && *e.Title != now.Title {
		if _, err := bug.SetTitle(b, author, at, *e.Title, nil); err != nil {
			return err
		}
	}
	if e.Description != nil && *e.Description != now.Comments[0].Message {
		if _, _, err := bug.EditCreateComment(b, author, at, *e.Description, nil, nil); err != nil {
			return err
		}
	}
	if add, remove := netLabels(now, e.Add, e.Remove); len(add)+len(remove) > 0 {
		if _, err := bug.ForceChangeLabels(b, author, at, add, remove, nil); err != nil {
			return err
		}
	}
	if e.Closed != nil && *e.Closed != (now.Status == common.ClosedStatus) {
		set := bug.Open
		if *e.Closed {
			set = bug.Close
		}
		if _, err := set(b, author, at, nil); err != nil {
			return err
		}
	}
	if !b.NeedCommit() {
		return nil
	}
	return b.Commit(ctx, r.git)
}
