// This file reads a command's commits back as a step: the net change they made
// to each task, and the tasks they removed, for the TUI to revert.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/task"
)

// Step is what a command's commits did to the board.
type Step struct {
	// Changes are the net over all the commits, as the journal gives them;
	// none for a task that is off the board.
	Changes []task.TaskChange
	Removed []Removal
	// Missing are the other tasks the commits wrote to that cannot be read
	// on the board now: gone since, or not readable by this tasker.
	Missing []string
}

// Removal is a task a step took off the board, with the head it had.
type Removal struct{ ID, Head string }

// ReadStep reads the board commits, oldest first, as one step. A task one
// commit removes and a later one puts back is not removed.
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
	removed, err := r.removedBy(ctx, commits)
	if err != nil {
		return Step{}, err
	}
	step := Step{Removed: removed}
	for _, p := range packs {
		if len(j.opsOf(p)) == 0 && !slices.Contains(step.Missing, p.id) &&
			!slices.ContainsFunc(removed, func(r Removal) bool { return r.ID == p.id }) {
			step.Missing = append(step.Missing, p.id)
		}
	}
	step.Changes = j.changes(slices.DeleteFunc(packs, func(p journalPack) bool {
		return slices.Contains(step.Missing, p.id)
	}))
	return step, nil
}

// removedBy lists, by id, the tasks the commits took off the board: a head in
// the parent of a commit that the commit lacks. The last head counts.
func (r *Repo) removedBy(ctx context.Context, commits []string) ([]Removal, error) {
	heads := map[string]repository.Hash{}
	for _, h := range commits {
		c, err := r.board.objects.ReadCommit(ctx, repository.Hash(h))
		if err != nil {
			return nil, fmt.Errorf("tasker: board commit %s: %w", h, err)
		}
		var parent repository.Hash
		if len(c.Parents) > 0 {
			parent = c.Parents[0]
		}
		before, err := commitHeads(ctx, r.board.objects, parent)
		if err != nil {
			return nil, err
		}
		after, err := commitHeads(ctx, r.board.objects, repository.Hash(h))
		if err != nil {
			return nil, err
		}
		for id := range after {
			delete(heads, id)
		}
		for id, head := range before {
			if _, ok := after[id]; !ok {
				heads[id] = head
			}
		}
	}
	var out []Removal
	for id, head := range heads {
		out = append(out, Removal{ID: id, Head: head.String()})
	}
	slices.SortFunc(out, func(a, b Removal) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// Restore brings a removed task back, with the head it had. It does nothing
// when the task is on the board.
func (r *Repo) Restore(id, head string) error {
	err := r.board.UpdateRef(context.Background(), bugsNamespace, id, "", repository.Hash(head))
	if errors.Is(err, repository.ErrRefChanged) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("tasker: restoring task %s: %w", id, err)
	}
	return nil
}
