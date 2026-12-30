// This file is where a Repair — a correction task.NewBoard made in memory —
// becomes a commit.
package app

import (
	"slices"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
)

// Heal writes every repair the current board carries back to the repository,
// reloads, and returns the repairs it wrote.
//
// The repairs of all tasks are written together, as one board commit: an
// import can leave every task to repair. All of them land or none does, so a
// heal cut off midway is found and made again by the next command.
//
// A task that carries several repairs is healed by one write, not one
// per repair: its repairs' Add and Remove labels are combined first, so
// the board's "one operation per repaired task" promise survives into the
// write. The repairs it returns are those combined ones, so none carries the
// Message of the repair it came from. A board with no repairs writes nothing
// at all and returns nil, nil — the common case, since most commands run
// against an already-healthy board, and the point of a Repair existing in
// memory is precisely to avoid a write when nothing is wrong.
//
// Identity is checked before the first write is attempted, not discovered
// partway through: a repository with no usable git user.email must fail
// whole, leaving every repair unwritten, rather than leaving some tasks
// healed and others not because the one with the missing identity happened
// to sort later. The repairs' write checks identity too, but the conversions
// come before it — too late to promise that nothing of this Heal landed.
//
// Heal is the first act of every command that writes anything, called before
// it resolves any reference: healing can change which task holds an alias or
// where a reference points, so a reference has to resolve against the healed
// board.
//
// Legacy categories are converted first (see convert), each in commits of its
// own, then the repairs are written.
//
// A mid-run write failure returns immediately, without reloading: the
// board already in memory goes stale at that point, but that is acceptable
// because the only thing a caller does with an error from Heal is abort, and
// the *App handle — stale board and all — is being discarded right along
// with it, never read again.
func (a *App) Heal() ([]task.Repair, error) {
	return a.heal(false)
}

// healFolded is Heal for a command whose own writes caused every repair:
// the repairs go into the command's commit instead of keeping it from being
// squashed. ImportTasker uses it after its writes. Command already healed
// the board in its own commit before fn ran, so every repair this heal
// writes (aliases for the new open tasks, a pull-back of a parent ahead of
// its work) is a consequence of the import's own writes and belongs in its
// commit.
func (a *App) healFolded() ([]task.Repair, error) {
	return a.heal(true)
}

// heal is Heal and healFolded: foldIntoCommand leaves the open command scope
// squashable even when the heal writes something.
func (a *App) heal(foldIntoCommand bool) ([]task.Repair, error) {
	repairs := a.board.Repairs
	conversions := a.board.Conversions
	if len(repairs) == 0 && len(conversions) == 0 {
		return nil, nil
	}

	if _, err := a.repo.Identity(); err != nil {
		return nil, err
	}
	// Conversions come first: a category bug has to exist before any story
	// can point at it.
	for _, c := range conversions {
		if err := a.convert(c); err != nil {
			return nil, err
		}
	}

	repairs = netRepairs(repairs, a.snaps)
	// A heal inside a command is a write the user did not ask for: it must
	// not vanish into the command's commit. One that writes nothing leaves
	// the command squashable, and so does a heal folded into the command.
	if !foldIntoCommand && a.scope == scopeCommand && (len(conversions) > 0 || len(repairs) > 0) {
		a.repo.Unsquashable()
	}
	// netRepairs left one repair per task, so repairs is the write order.
	changes := make([]gitbug.Change, len(repairs))
	for i, c := range repairs {
		changes[i] = gitbug.Change{ID: c.TaskID, Add: c.Add, Remove: c.Remove, Close: c.Close, Reopen: c.Reopen}
	}
	if err := a.repo.ChangeMany(changes); err != nil {
		return nil, err
	}

	if err := a.Reload(); err != nil {
		return nil, err
	}
	return repairs, nil
}

// convert writes one legacy category as a category bug and repoints every
// story still carrying one of its slug labels at it.
func (a *App) convert(c task.Conversion) error {
	id, err := a.repo.Create(c.Name, "", []string{
		task.KindPrefix + task.KindCategory,
		task.OrdPrefix + c.Ord,
	})
	if err != nil {
		return err
	}
	stories := make([]gitbug.Change, len(c.Stories))
	for i, s := range c.Stories {
		stories[i] = gitbug.Change{
			ID:     s.ID,
			Add:    []string{task.CatPrefix + id},
			Remove: []string{task.CatPrefix + s.Slug},
		}
	}
	return a.repo.ChangeMany(stories)
}

// netRepairs is one repair per task, holding only what writing it would
// change: each task's repairs combined, in the order the tasks first appear;
// then, against the stored state in snaps, the Adds the task already holds,
// the Removes it does not hold and a Close or Reopen that matches its state
// dropped. Repairs of one entity can contradict each other (one drops a label
// another adds); the label ends up held, not removed. A task left with
// nothing to write is dropped, so the result is exactly what Heal writes.
// A task missing from snaps is not trimmed.
func netRepairs(repairs []task.Repair, snaps []task.Snapshot) []task.Repair {
	stored := make(map[string]task.Snapshot, len(snaps))
	for _, s := range snaps {
		stored[s.ID] = s
	}

	var order []string
	byTask := make(map[string]*task.Repair, len(repairs))
	for _, r := range repairs {
		combined, ok := byTask[r.TaskID]
		if !ok {
			combined = &task.Repair{TaskID: r.TaskID}
			byTask[r.TaskID] = combined
			order = append(order, r.TaskID)
		}
		combined.Add = append(combined.Add, r.Add...)
		combined.Remove = append(combined.Remove, r.Remove...)
		combined.Close = combined.Close || r.Close
		combined.Reopen = combined.Reopen || r.Reopen
	}

	var net []task.Repair
	for _, id := range order {
		c := byTask[id]
		c.Remove = slices.DeleteFunc(c.Remove, func(l string) bool {
			return slices.Contains(c.Add, l)
		})
		if s, ok := stored[id]; ok {
			c.Add = slices.DeleteFunc(c.Add, func(l string) bool {
				return slices.Contains(s.Labels, l)
			})
			c.Remove = slices.DeleteFunc(c.Remove, func(l string) bool {
				return !slices.Contains(s.Labels, l)
			})
			c.Close = c.Close && !s.Closed
			c.Reopen = c.Reopen && s.Closed
		}
		if len(c.Add) == 0 && len(c.Remove) == 0 && !c.Close && !c.Reopen {
			continue
		}
		net = append(net, *c)
	}
	return net
}
