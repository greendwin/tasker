// This file is where a Repair — a correction task.NewBoard made in memory —
// becomes a commit.
package app

import "github.com/greendwin/tasker/internal/task"

// Heal writes every repair the current board carries back to the repository,
// reloads, and returns the repairs it wrote.
//
// A task that carries several repairs is healed by one SetLabels call, not
// one per repair: its repairs' Add and Remove labels are combined first, so
// the board's "one operation per repaired task" promise survives into the
// write. A board with no repairs writes nothing at all and returns nil, nil —
// the common case, since most commands run against an already-healthy board,
// and the point of a Repair existing in memory is precisely to avoid a write
// when nothing is wrong.
//
// Identity is checked before the first write is attempted, not discovered
// partway through: a repository with no usable git user.email must fail
// whole, leaving every repair unwritten, rather than leaving some tasks
// healed and others not because the one with the missing identity happened
// to sort later. SetLabels checks identity too, but only once it is already
// resolving the task it is about to change — too late to promise that nothing
// of this Heal landed.
//
// Heal is the first act of every command that writes anything, called before
// it resolves any reference: healing can change which task holds an alias or
// where a reference points, so a reference has to resolve against the healed
// board.
//
// A mid-run SetLabels failure returns immediately, without reloading: the
// board already in memory goes stale at that point, but that is acceptable
// because the only thing a caller does with an error from Heal is abort, and
// the *App handle — stale board and all — is being discarded right along
// with it, never read again.
func (a *App) Heal() ([]task.Repair, error) {
	repairs := a.board.Repairs
	if len(repairs) == 0 {
		return nil, nil
	}

	if _, err := a.repo.Identity(); err != nil {
		return nil, err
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
	}

	for _, id := range order {
		c := byTask[id]
		if err := a.repo.SetLabels(id, c.Add, c.Remove); err != nil {
			return nil, err
		}
	}

	if err := a.Reload(); err != nil {
		return nil, err
	}
	return repairs, nil
}
