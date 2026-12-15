// This file imports git-bug's tickets onto the board: every ticket under the
// local refs/bugs and every identity under refs/identities that the board
// lacks is converted (see convert.go) and added in one board commit. In copy
// mode git-bug's refs stay as they are.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/git-bug/git-bug/repository"
)

// ImportMode is what Import does with git-bug's refs once their tickets are
// on the board.
type ImportMode int

const (
	// ImportCopy keeps git-bug's refs.
	ImportCopy ImportMode = iota
	// ImportMove deletes them, after a backup.
	ImportMove
)

// ImportResult is what an import found and did.
type ImportResult struct {
	Tickets, Identities int // imported by this run
	// Already counts the tickets on the board with the same history.
	Already int
	// Changed names, sorted, as bugs/<id> or identities/<id>, what is on the
	// board with another head; the board's version is kept.
	Changed []string
	// TrackingOnly counts the tickets only under refs/remotes/*/bugs, which
	// copy mode does not import.
	TrackingOnly int
	// Backup is the bundle a move wrote.
	Backup string
	// Deleted reports that a move deleted the old refs.
	Deleted bool
	// StagingRemoved reports that a 0.5 refs/tasker/upgrade was deleted.
	StagingRemoved bool
	// Outdated names, sorted, the refs in git-bug's outdated 40-hex id format,
	// which an import leaves as they are.
	Outdated []string
}

// Import brings the git-bug tickets under the local refs/bugs, and every
// identity under refs/identities, onto the board of the repository containing
// dir, in one board commit; what the board already has is kept as it is.
// It refuses signed history with a *SignedError, writing nothing.
func Import(dir string, mode ImportMode) (ImportResult, error) {
	if mode != ImportCopy {
		return ImportResult{}, errors.New("tasker: importing in move mode is not supported yet")
	}
	ctx := context.Background()
	src, err := openGitBugRefs(dir)
	if err != nil {
		return ImportResult{}, err
	}
	defer func() { _ = src.repo.Close() }()

	var res ImportResult
	// Informational: a failed listing leaves Outdated empty.
	res.Outdated, _ = outdatedRefs(src.gitDir)
	local, trackingOnly, err := countTickets(ctx, src.objects)
	if err != nil {
		return res, err
	}
	res.TrackingOnly = trackingOnly
	if local == 0 {
		return res, nil
	}

	heads, err := oldHeadsOf(ctx, src.objects, "")
	if err != nil {
		return res, err
	}
	for _, ns := range oldNamespaces {
		maps.DeleteFunc(heads[ns], func(key string, _ repository.Hash) bool {
			return !isOldRef("refs/" + ns + "/" + key)
		})
	}
	nodes := map[repository.Hash]repository.Hash{}
	if err := convertNodes(ctx, src.objects, src.gitDir, heads, nodes); err != nil {
		return res, err
	}

	board := newBoardStorage(src.objects, openBoardRef(src.objects, src.gitDir, src.dir))
	found := res
	add := func(root repository.Hash) (repository.Hash, ImportResult, error) {
		return importHeads(ctx, src.objects, root, heads, nodes, found)
	}
	// The message is counted against the tip now; a round retried after a
	// racing write commits the same counts, which then may be off.
	_, root, err := board.ref.tip(ctx)
	if err != nil {
		return res, err
	}
	_, planned, err := add(root)
	if err != nil {
		return res, err
	}
	message := fmt.Sprintf("tasker upgrade: %d tickets, %d identities from refs/bugs\n", planned.Tickets, planned.Identities)
	err = board.writeBoard(ctx, message, func(root repository.Hash) (repository.Hash, bool, error) {
		next, counted, err := add(root)
		res = counted
		return next, counted.Tickets+counted.Identities > 0, err
	})
	return res, err
}

// importHeads adds to the board tree root every entity of heads it lacks, at
// the node of its old head, and returns the new tree with base's counts
// raised: an entity added is a ticket or an identity imported; a ticket at
// the same node is Already there; any other head differing is Changed, in
// sorted order since bugs sorts before identities.
func importHeads(ctx context.Context, objects *repository.GoGitRepo, root repository.Hash, heads oldHeads, nodes map[repository.Hash]repository.Hash, base ImportResult) (repository.Hash, ImportResult, error) {
	res := base
	next := root
	for _, ns := range oldNamespaces {
		for _, key := range sortedKeys(heads[ns]) {
			want := nodes[heads[ns][key]]
			have, err := boardHead(ctx, objects, boardRefName, root, ns, key)
			if err != nil {
				return "", base, err
			}
			switch {
			case have == "":
				if next, err = boardWithHead(ctx, objects, next, ns, key, want); err != nil {
					return "", base, fmt.Errorf("tasker: importing %s/%s: %w", ns, key, err)
				}
				if ns == bugsNamespace {
					res.Tickets++
				} else {
					res.Identities++
				}
			case have == want:
				if ns == bugsNamespace {
					res.Already++
				}
			default:
				res.Changed = append(res.Changed, ns+"/"+key)
			}
		}
	}
	return next, res, nil
}

// CountTickets counts the git-bug tickets of the repository containing dir:
// those under the local refs/bugs, and those only under a remote's
// refs/remotes/<r>/bugs, each counted once however many remotes have it.
func CountTickets(dir string) (local, trackingOnly int, err error) {
	src, err := openGitBugRefs(dir)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = src.repo.Close() }()
	return countTickets(context.Background(), src.objects)
}

func countTickets(ctx context.Context, objects *repository.GoGitRepo) (local, trackingOnly int, err error) {
	refs, err := oldRefHashes(ctx, objects)
	if err != nil {
		return 0, 0, fmt.Errorf("tasker: listing the git-bug refs: %w", err)
	}
	locals := map[string]bool{}
	tracked := map[string]bool{}
	for name := range refs {
		remote, ns, key, _ := parseOldRef(name)
		if ns != bugsNamespace {
			continue
		}
		if remote == "" {
			locals[key] = true
		} else {
			tracked[key] = true
		}
	}
	for key := range tracked {
		if !locals[key] {
			trackingOnly++
		}
	}
	return len(locals), trackingOnly, nil
}

// gitBugRefs is the git objects and refs of a repository, opened as the board
// opens them, to read git-bug's refs and write the board beside them.
type gitBugRefs struct {
	repo    repository.Repo // closes objects
	objects *repository.GoGitRepo
	gitDir  string // the common git directory
	dir     string // absolute; where the git config is read from
}

func openGitBugRefs(dir string) (gitBugRefs, error) {
	dir, err := absDir(dir)
	if err != nil {
		return gitBugRefs{}, err
	}
	gitDir, err := repository.FindGitDir(dir)
	if err != nil {
		return gitBugRefs{}, fmt.Errorf("tasker: %w", err)
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return gitBugRefs{}, err
	}
	if err := checkRepoFormat(cfg); err != nil {
		return gitBugRefs{}, err
	}
	repo, err := repository.OpenDefault(gitDir, boardNamespace)
	if err != nil {
		return gitBugRefs{}, fmt.Errorf("tasker: opening %s: %w", gitDir, err)
	}
	composed, ok := repo.(*repository.ComposedRepo)
	if !ok {
		_ = repo.Close()
		return gitBugRefs{}, fmt.Errorf("tasker: opening %s: unexpected repository type %T", gitDir, repo)
	}
	objects, err := boardObjects(repo, composed, gitDir)
	if err != nil {
		return gitBugRefs{}, err
	}
	return gitBugRefs{repo: repo, objects: objects, gitDir: gitDir, dir: dir}, nil
}
