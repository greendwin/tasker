// This file rebuilds the task clocks before git-bug's cache opens. git-bug
// rebuilds a missing or corrupt clock from every entity, and fails on the first
// one it cannot read; tasker rebuilds them the same way but skips such an
// entity, so git-bug finds usable clocks and a damaged task becomes a stub.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"github.com/greendwin/tasker/internal/gitbug/engine/util/lamport"
)

// The clocks ordering bugs, and the tree entries that record an entity's times,
// as git-bug names them.
var (
	createClock = fmt.Sprintf("%s-create", bug.Namespace)
	editClock   = fmt.Sprintf("%s-edit", bug.Namespace)
)

const (
	createClockEntry = "create-clock-"
	editClockEntry   = "edit-clock-"
)

// ensureClocks makes the bug clocks usable: when either is missing or corrupt,
// it creates both from the highest times of the entities it can read, the way
// git-bug's rebuildClocks does from all of them. Another process can rebuild
// them at the same time: whichever creates a clock, the other's witness raises
// it to the higher of the two.
func ensureClocks(ctx context.Context, repo repository.Repo) error {
	usable := true
	for _, name := range []string{createClock, editClock} {
		ok, err := clockUsable(repo, name)
		if err != nil {
			return err
		}
		usable = usable && ok
	}
	if usable {
		return nil
	}

	heads, err := repo.ListRefs(ctx, bugsNamespace)
	if err != nil {
		return err
	}
	var createTime, editTime lamport.Time
	for _, head := range heads {
		create, edit, err := entityClocks(ctx, repo, head)
		if err != nil {
			// A damaged entity: git-bug never loads it, and Snapshots
			// reports it. Its times are not folded in, not even a readable
			// head's: git-bug witnesses an entity's times when it loads it,
			// and this one is never loaded.
			continue
		}
		createTime = max(createTime, create)
		editTime = max(editTime, edit)
	}

	if err := rebuildClock(repo, createClock, createTime); err != nil {
		return err
	}
	return rebuildClock(repo, editClock, editTime)
}

// clockUsable reports whether a clock exists and can issue times.
func clockUsable(repo repository.Repo, name string) (bool, error) {
	clock, err := repo.GetClock(name)
	if err == nil {
		_, err = clock.Time()
	}
	if errors.Is(err, lamport.ErrClockNotExist) || errors.Is(err, lamport.ErrClockCorrupt) {
		return false, nil
	}
	return err == nil, err
}

// rebuildClock is git-bug's: it creates the clock at time, or raises the
// existing one to it. With no entity to witness, a clock starts at 1.
func rebuildClock(repo repository.Repo, name string, time lamport.Time) error {
	clock, err := repo.GetOrCreateClock(name, max(time, 1))
	if err != nil {
		return err
	}
	return clock.Witness(time)
}

// entityClocks is git-bug's readClockNoCheck: the edit time of the entity
// whose last commit is head, and the creation time of its root, reached by
// first parents. It fails when a commit or tree cannot be read, a clock entry
// does not parse, or either time is missing.
func entityClocks(ctx context.Context, repo repository.Repo, head repository.Hash) (create, edit lamport.Time, err error) {
	commit, err := repo.ReadCommit(ctx, head)
	if err != nil {
		return 0, 0, err
	}
	create, edit, err = commitClocks(ctx, repo, commit)
	if err != nil {
		return 0, 0, err
	}
	for len(commit.Parents) > 0 {
		commit, err = repo.ReadCommit(ctx, commit.Parents[0])
		if err != nil {
			return 0, 0, err
		}
	}
	create, _, err = commitClocks(ctx, repo, commit)
	if err != nil {
		return 0, 0, err
	}
	if create == 0 {
		return 0, 0, errors.New("creation lamport time not set")
	}
	if edit == 0 {
		return 0, 0, errors.New("edit lamport time not set")
	}
	return create, edit, nil
}

// commitClocks reads the times recorded in commit's tree, 0 for one it lacks.
func commitClocks(ctx context.Context, repo repository.Repo, commit repository.Commit) (create, edit lamport.Time, err error) {
	entries, err := repo.ReadTree(ctx, commit.TreeHash)
	if err != nil {
		return 0, 0, err
	}
	for _, entry := range entries {
		switch {
		case strings.HasPrefix(entry.Name, createClockEntry):
			v, err := strconv.ParseUint(strings.TrimPrefix(entry.Name, createClockEntry), 10, 64)
			if err != nil {
				return 0, 0, fmt.Errorf("can't read creation lamport time: %w", err)
			}
			create = lamport.Time(v)
		case strings.HasPrefix(entry.Name, editClockEntry):
			v, err := strconv.ParseUint(strings.TrimPrefix(entry.Name, editClockEntry), 10, 64)
			if err != nil {
				return 0, 0, fmt.Errorf("can't read edit lamport time: %w", err)
			}
			edit = lamport.Time(v)
		}
	}
	return create, edit, nil
}
