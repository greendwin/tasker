package gitbug

import (
	"context"
	"fmt"
	"slices"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// commitStore is an objectStore that also reads commits, as board commits are.
type commitStore interface {
	objectStore
	ReadCommit(ctx context.Context, hash repository.Hash) (repository.Commit, error)
}

// relation says how the local board tip stands to the remote's.
type relation int

const (
	relEqual    relation = iota // same tip: nothing to do
	relAhead                    // the remote's tip is behind ours: push
	relBehind                   // our tip is behind the remote's: fast-forward
	relDiverged                 // each has commits the other lacks
)

// relate compares two board tips; "" is an absent tip.
func relate(gitDir string, local, remote repository.Hash) (relation, error) {
	if local == remote {
		return relEqual, nil
	}
	if remote == "" {
		return relAhead, nil
	}
	if local == "" {
		return relBehind, nil
	}
	remoteIsOld, err := isAncestor(gitDir, remote, local)
	if err != nil {
		return 0, err
	}
	if remoteIsOld {
		return relAhead, nil
	}
	localIsOld, err := isAncestor(gitDir, local, remote)
	if err != nil {
		return 0, err
	}
	if localIsOld {
		return relBehind, nil
	}
	return relDiverged, nil
}

// isAncestor reports whether commit a is an ancestor of commit b.
func isAncestor(gitDir string, a, b repository.Hash) (bool, error) {
	code, _, stderr, err := gitExit(gitDir, "merge-base", "--is-ancestor", a.String(), b.String())
	if err != nil {
		return false, fmt.Errorf("tasker: %w", err)
	}
	switch code {
	case 0:
		return true, nil
	case 1: // not an ancestor
		return false, nil
	}
	return false, gitFailed("merge-base --is-ancestor "+a.String()+" "+b.String(), code, stderr)
}

// changedHeads lists, sorted, the tasks whose head in board commit a is
// present and differs from board commit b's, absent in b included. An empty
// commit is the empty board.
func changedHeads(ctx context.Context, s commitStore, a, b repository.Hash) ([]string, error) {
	ha, err := commitHeads(ctx, s, a)
	if err != nil {
		return nil, err
	}
	hb, err := commitHeads(ctx, s, b)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for id, head := range ha {
		if hb[id] != head {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// commitHeads is the tasks' heads in the board commit; "" gives none.
func commitHeads(ctx context.Context, s commitStore, commit repository.Hash) (map[string]repository.Hash, error) {
	if commit == "" {
		return map[string]repository.Hash{}, nil
	}
	c, err := s.ReadCommit(ctx, commit)
	if err != nil {
		return nil, fmt.Errorf("tasker: board commit %s: %w", commit, err)
	}
	return boardHeads(ctx, s, commit.String(), c.TreeHash, bugsNamespace)
}
