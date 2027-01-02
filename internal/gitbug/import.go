// This file imports git-bug's tickets onto the board: every ticket under the
// local refs/bugs and every identity under refs/identities that the board
// lacks is converted (see convert.go) and added in one board commit. In copy
// mode git-bug's refs stay as they are; in move mode the remotes' tracking
// refs are merged in first, and the refs are backed up and deleted after.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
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
	// board without git-bug's head in its history: changed in git-bug since
	// an earlier import. The board's version is kept.
	Changed []string
	// TrackingOnly counts the tickets only under refs/remotes/*/bugs, which
	// copy mode does not import.
	TrackingOnly int
	// Backup is the bundle a move wrote.
	Backup string
	// EarlierBackups is the other backup-*.bundle files beside Backup,
	// written by earlier moves (an interrupted one leaves a whole bundle).
	EarlierBackups []string
	// Deleted reports that a move deleted the old refs.
	Deleted bool
	// StagingRemoved reports that a 0.5 refs/tasker/upgrade was deleted.
	StagingRemoved bool
	// Outdated names, sorted, the refs in git-bug's outdated 40-hex id format,
	// which an import leaves as they are.
	Outdated []string
}

// ErrImportChanged is a move that found tickets or identities changed in
// git-bug since an earlier import, and so deleted nothing.
var ErrImportChanged = errors.New("tasker: these changed in git-bug since an earlier import, so nothing was deleted")

// ImportChangedAdvice follows the list of an ImportChangedError.
const ImportChangedAdvice = "The import landed; refs/bugs was kept. Deleting these refs by hand drops git-bug's newer edits."

// ImportChangedError names what ErrImportChanged found, as
// ImportResult.Changed does.
type ImportChangedError struct{ Refs []string }

func (e *ImportChangedError) Error() string {
	var b strings.Builder
	b.WriteString(ErrImportChanged.Error() + ":")
	for _, ref := range e.Refs {
		b.WriteString("\n  " + ref)
	}
	b.WriteString("\n" + ImportChangedAdvice)
	return b.String()
}

func (e *ImportChangedError) Unwrap() error { return ErrImportChanged }

// importStep runs after each named step of a move: "import" after the board
// write, "backup" after the bundle. An error stops the move there, as an
// interrupt would. Tests only.
var importStep = func(step string) error { return nil }

// Import brings the git-bug tickets under the local refs/bugs, and every
// identity under refs/identities or only under a remote's tracking refs, onto
// the board of the repository containing
// dir, in one board commit; what the board already has is kept as it is.
// It refuses tickets and identities in another format version than git-bug
// 0.12's with a *FormatError, changing nothing.
// It refuses signed history with a *SignedError, writing nothing to the board
// and deleting no git-bug ref; by then a leftover 0.5 refs/tasker/upgrade has
// been deleted and, in a move, the tracking refs merged. A move
// first merges each remote's tracking refs into the local ones, and once the
// board has every ticket and identity as git-bug has it, backs the old refs
// up and deletes them, tracking refs included; when the board's history of
// any lacks git-bug's head, it deletes nothing and returns an
// *ImportChangedError.
func Import(dir string, mode ImportMode) (ImportResult, error) {
	ctx := context.Background()
	start := time.Now()
	src, err := openObjects(dir, boardNamespace)
	if err != nil {
		return ImportResult{}, err
	}
	defer func() { _ = src.repo.Close() }()

	var res ImportResult
	if err := checkStagingRef(ctx, src); err != nil {
		return res, err
	}
	// Before anything changes: its message says nothing was deleted.
	if err := checkImportFormats(ctx, src, mode); err != nil {
		return res, err
	}
	if res.StagingRemoved, err = removeStagingRef(ctx, src); err != nil {
		return res, err
	}
	if res.Outdated, err = outdatedRefs(src.gitDir); err != nil {
		return res, err
	}
	if mode == ImportMove {
		if err := mergeTracking(ctx, src); err != nil {
			return res, err
		}
	}
	snapshot, err := oldRefHashes(ctx, src.objects)
	if err != nil {
		return res, fmt.Errorf("tasker: listing the git-bug refs: %w", err)
	}
	_, res.TrackingOnly = ticketCounts(snapshot)
	heads, remotes := splitOldRefs(snapshot)
	for id, head := range trackingIdentities(heads, remotes) {
		heads["identities"][id] = head
	}
	// Nothing to import, and in a move nothing to delete either.
	if len(heads[bugsNamespace])+len(heads["identities"]) == 0 && (mode == ImportCopy || len(snapshot) == 0) {
		return res, nil
	}
	nodes := map[repository.Hash]repository.Hash{}
	if err := convertNodes(ctx, src.objects, src.gitDir, heads, nodes); err != nil {
		return res, err
	}
	board := newBoardStorage(src.objects, openBoardRef(src.objects, src.gitDir, src.dir))
	// The counts reach res only once the board write landed: a failed write
	// imported nothing.
	var counted ImportResult
	message := func() string {
		return fmt.Sprintf("tasker upgrade: %d tickets, %d identities from refs/bugs\n", counted.Tickets, counted.Identities)
	}
	err = board.writeBoard(ctx, message, func(root repository.Hash) (repository.Hash, bool, error) {
		next, round, err := importHeads(ctx, src.objects, root, heads, nodes, res)
		counted = round
		return next, round.Tickets+round.Identities > 0, err
	})
	if err != nil {
		return res, err
	}
	res = counted
	if err := importStep("import"); err != nil {
		return res, err
	}
	if mode != ImportMove {
		return res, nil
	}

	if len(res.Changed) > 0 {
		return res, &ImportChangedError{Refs: res.Changed}
	}
	if res.Backup, err = backupOldRefs(src.gitDir, sortedKeys(snapshot)); err != nil {
		return res, err
	}
	if err := importStep("backup"); err != nil {
		return res, err
	}
	if err := deleteOldRefs(src.gitDir, snapshot); err != nil {
		return res, err
	}
	res.Deleted = true
	// The move is finished: the temporaries an interrupted run left before
	// this one started are swept now, since no later backup would. One
	// changed since may be another run's, still writing; the margin keeps
	// one whose coarse mtime reads a little early. Both steps are
	// housekeeping: a failure must not report the finished move as failed,
	// so it leaves the leftovers, or the list empty, for the next move.
	folder := filepath.Dir(res.Backup)
	_ = removeTemporaries(folder, start.Add(-sweepMargin), backupTemporaries...)
	res.EarlierBackups, _ = backupsIn(folder, res.Backup)
	return res, nil
}

// sweepMargin is how much earlier than its start a move's sweep stops: a
// filesystem with coarse mtimes (FAT keeps 2 s) may date a file written just
// after the start before it.
const sweepMargin = 3 * time.Second

// ErrStagingOnly is a refs/tasker/upgrade that may hold the only copy of the
// tasks: there is no board and no git-bug ticket to import instead.
var ErrStagingOnly = errors.New("tasker: refs/tasker/upgrade holds an unfinished tasker 0.5 upgrade and there is no board; run tasker 0.5's tasker upgrade to finish it, or delete the ref by hand")

// checkStagingRef refuses, changing nothing, a refs/tasker/upgrade that is
// the only place the tasks are.
func checkStagingRef(ctx context.Context, src repoObjects) error {
	staging, err := optionalRef(ctx, src.objects, src.gitDir, boardRefNamespace, stagingRefKey)
	if err != nil || staging == "" {
		return err
	}
	board, err := optionalRef(ctx, src.objects, src.gitDir, boardRefNamespace, boardRefKey)
	if err != nil || board != "" {
		return err
	}
	refs, err := oldRefHashes(ctx, src.objects)
	if err != nil {
		return fmt.Errorf("tasker: listing the git-bug refs: %w", err)
	}
	if heads, _ := splitOldRefs(refs); len(heads[bugsNamespace]) == 0 {
		return ErrStagingOnly
	}
	return nil
}

// removeStagingRef deletes the refs/tasker/upgrade a 0.5 upgrade left,
// reporting whether there was one.
func removeStagingRef(ctx context.Context, src repoObjects) (bool, error) {
	staging, err := optionalRef(ctx, src.objects, src.gitDir, boardRefNamespace, stagingRefKey)
	if err != nil || staging == "" {
		return false, err
	}
	if err := updateRefs(src.gitDir, "delete "+stagingRefName+" "+staging.String()+"\n"); err != nil {
		return false, fmt.Errorf("tasker: deleting %s: %w", stagingRefName, err)
	}
	return true, nil
}

// mergeTracking merges each remote's tracking refs into the local old refs,
// as git-bug's pull would, through git-bug's own cache in <gitdir>/git-bug.
// Any entity failing to merge fails it, naming them all.
func mergeTracking(ctx context.Context, src repoObjects) error {
	o, err := openObjects(src.dir, oldNamespace)
	if err != nil {
		return err
	}
	// The filter hides the refs merge must not touch.
	filter := &mergeFilter{RepoData: o.objects}
	o.composed.RepoData = filter
	old, err := openCache(o.composed, o.gitDir, func(string) repository.ChangeSource { return nil })
	if err != nil {
		return err // openCache closed composed
	}
	defer func() { _ = old.Close() }()
	return merge(ctx, old, filter, src.gitDir)
}

// deleteOldRefs deletes the old refs of snapshot, all or none, each at its
// commit there. When one has moved since, it fails with ErrOldStorageChanged
// naming them.
func deleteOldRefs(gitDir string, snapshot map[string]repository.Hash) error {
	var del strings.Builder
	for _, name := range sortedKeys(snapshot) {
		fmt.Fprintf(&del, "delete %s %s\n", name, snapshot[name])
	}
	if err := updateRefs(gitDir, del.String()); err != nil {
		// A ref that moved (git-bug wrote to it) fails the whole
		// transaction; anything else is git's own error.
		if moved := movedRefs(gitDir, snapshot); len(moved) > 0 {
			return fmt.Errorf("%w:\n%s", ErrOldStorageChanged, shownRefs(moved))
		}
		return fmt.Errorf("tasker: deleting git-bug's refs: %w", err)
	}
	return nil
}

// trackingIdentities are the identities some remote's tracking refs hold and
// heads lacks, id → head; one several remotes hold is taken at the head of the
// first remote by name. Tickets are not looked at: copy leaves those that are
// only fetched alone, but the authors of the local ones may be.
func trackingIdentities(heads oldHeads, remotes map[string]oldHeads) map[string]repository.Hash {
	found := map[string]repository.Hash{}
	for _, remote := range sortedKeys(remotes) {
		for id, head := range remotes[remote]["identities"] {
			if _, local := heads["identities"][id]; local {
				continue
			}
			if _, seen := found[id]; !seen {
				found[id] = head
			}
		}
	}
	return found
}

// oldTracking reads git-bug's tracking refs in old, refs/remotes/<r>/<ns>/<key>
// for git-bug's namespaces, as remote → its git-bug heads.
func oldTracking(ctx context.Context, old *Repo) (map[string]oldHeads, error) {
	refs, err := oldRefHashes(ctx, old.git)
	if err != nil {
		return nil, fmt.Errorf("tasker: listing git-bug's tracking refs: %w", err)
	}
	_, remotes := splitOldRefs(refs)
	return remotes, nil
}

// importHeads adds to the board tree root every entity of heads it lacks, at
// the node of its old head, and returns the new tree with base's counts
// raised: an entity added is a ticket or an identity imported; a ticket whose
// board history holds the node (at its head, or below edits made on the
// board since) is Already there; any other is Changed, in sorted order since
// bugs sorts before identities.
func importHeads(ctx context.Context, objects *repository.GoGitRepo, root repository.Hash, heads oldHeads, nodes map[repository.Hash]repository.Hash, base ImportResult) (repository.Hash, ImportResult, error) {
	res := base
	next := root
	for _, ns := range oldNamespaces {
		added := map[string]repository.Hash{}
		for _, key := range sortedKeys(heads[ns]) {
			want := nodes[heads[ns][key]]
			have, err := boardHead(ctx, objects, boardRefName, root, ns, key)
			if err != nil {
				return "", base, err
			}
			switch {
			case have == "":
				added[key] = want
				if ns == bugsNamespace {
					res.Tickets++
				} else {
					res.Identities++
				}
			default:
				had, err := historyHolds(ctx, objects, have, want)
				if err != nil {
					return "", base, fmt.Errorf("tasker: reading the board's history of %s/%s: %w", ns, key, err)
				}
				switch {
				case !had:
					res.Changed = append(res.Changed, ns+"/"+key)
				case ns == bugsNamespace:
					res.Already++
				}
			}
		}
		var err error
		if next, err = boardWithHeads(ctx, objects, next, ns, added); err != nil {
			return "", base, fmt.Errorf("tasker: importing %w", err)
		}
	}
	return next, res, nil
}

// historyHolds reports whether node want is head or one of its ancestors,
// walking only the parents of head's own history.
func historyHolds(ctx context.Context, objects *repository.GoGitRepo, head, want repository.Hash) (bool, error) {
	seen := map[repository.Hash]bool{head: true}
	queue := []repository.Hash{head}
	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]
		if h == want {
			return true, nil
		}
		n, ok, err := readNode(ctx, objects, h)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, fmt.Errorf("tasker: %s is not a node", h)
		}
		for _, p := range n.Parents {
			if !seen[p] {
				seen[p] = true
				queue = append(queue, p)
			}
		}
	}
	return false, nil
}

// CountTickets counts the git-bug tickets of the repository containing dir:
// those under the local refs/bugs, and those only under a remote's
// refs/remotes/<r>/bugs, each counted once however many remotes have it; and
// the identities under the local refs/identities and those only under a
// remote's tracking refs, which an import brings too.
func CountTickets(dir string) (local, trackingOnly, identities int, err error) {
	src, err := openObjects(dir, boardNamespace)
	if err != nil {
		return 0, 0, 0, err
	}
	defer func() { _ = src.repo.Close() }()
	refs, err := oldRefHashes(context.Background(), src.objects)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("tasker: listing the git-bug refs: %w", err)
	}
	local, trackingOnly = ticketCounts(refs)
	heads, remotes := splitOldRefs(refs)
	return local, trackingOnly, len(heads["identities"]) + len(trackingIdentities(heads, remotes)), nil
}

// ticketCounts counts, as CountTickets does, the tickets among refs, the old
// refs by full name.
func ticketCounts(refs map[string]repository.Hash) (local, trackingOnly int) {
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
	return len(locals), trackingOnly
}
