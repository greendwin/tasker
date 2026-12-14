// This file moves a repository from the old storage onto the board: it backs
// up the old refs, merges their remote-tracking copies, converts them into a
// board staged on refs/tasker/upgrade (see convert.go), checks it through
// git-bug against the old storage (see parity.go), and only then switches the
// repository over and deletes the old refs.
package gitbug

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	gbidentity "github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/task"
)

// UpgradeState is what Upgrade found and did.
type UpgradeState int

const (
	// NothingToUpgrade: no old refs and no board.
	NothingToUpgrade UpgradeState = iota
	// AlreadyOnBoard: no old refs beside the board; the config is set.
	AlreadyOnBoard
	// Upgraded: the old storage is now on the board.
	Upgraded
	// Finished: an earlier run had deleted the old refs; this one finished
	// it. Its backup is in BackupDir.
	Finished
)

// UpgradeResult is what an upgrade converted: the local tasks, categories
// (bugs the task layer marks t:kind:category, counted apart from Tasks) and
// identities, the remotes given a tracking board (sorted), the backup bundle's
// path (empty when this run took none) and the folder the backups are kept in.
// Outdated names, sorted, the refs in git-bug's outdated 40-hex id format,
// which an upgrade leaves as they are.
type UpgradeResult struct {
	State                         UpgradeState
	Tasks, Categories, Identities int
	Remotes                       []string
	Backup                        string
	BackupDir                     string
	Outdated                      []string
}

var (
	ErrBoardBesideOldRefs = errors.New("tasker: a board already exists beside old refs")
	ErrOldStorageChanged  = errors.New("tasker: the old storage changed during the upgrade; close other tasker sessions and run tasker upgrade again")
)

const (
	// stagingRefKey names refs/tasker/upgrade, where the converted board
	// waits for the parity check.
	stagingRefKey = "upgrade"
	// upgradeCacheNamespace is the staged board's throwaway local storage,
	// <gitdir>/tasker-upgrade.
	upgradeCacheNamespace = "tasker-upgrade"
)

// upgradeStep runs after each named step of an upgrade: "backup", "merge",
// "convert", "parity", "config", "switch", "delete". An error stops the
// upgrade there, as an interrupt would.
var upgradeStep = func(step string) error { return nil }

// SetUpgradeStepForTest replaces the hook run after each upgrade step, so a
// test can stop an upgrade there. It returns the function that restores the
// real one. Tests only.
func SetUpgradeStepForTest(f func(step string) error) (restore func()) {
	prev := upgradeStep
	upgradeStep = f
	return func() { upgradeStep = prev }
}

// Upgrade brings the repository containing dir onto the board, whatever
// tasker.storage says. See the S4 spec for the states it tells apart and the
// steps it takes.
func Upgrade(dir string) (UpgradeResult, error) {
	ctx := context.Background()
	gitDir, err := repository.FindGitDir(dir)
	if err != nil {
		return UpgradeResult{}, fmt.Errorf("tasker: %w", err)
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return UpgradeResult{}, err
	}
	if err := checkRepoFormat(cfg); err != nil {
		return UpgradeResult{}, err
	}

	repo, err := repository.OpenDefault(gitDir, oldNamespace)
	if err != nil {
		return UpgradeResult{}, fmt.Errorf("tasker: opening %s: %w", gitDir, err)
	}
	composed, ok := repo.(*repository.ComposedRepo)
	if !ok {
		_ = repo.Close()
		return UpgradeResult{}, fmt.Errorf("tasker: opening %s: unexpected repository type %T", gitDir, repo)
	}
	objects, err := boardObjects(repo, composed, gitDir)
	if err != nil {
		return UpgradeResult{}, err
	}

	refs, data, staging, err := upgradeRefs(ctx, objects)
	if err != nil {
		_ = repo.Close()
		return UpgradeResult{}, err
	}
	switch {
	case len(refs) == 0 && staging != "":
		_ = repo.Close()
		if err := finishUpgrade(gitDir, data, staging); err != nil {
			return UpgradeResult{}, err
		}
		// Informational, and the refs are switched: a failed listing leaves
		// Outdated empty rather than report the finished upgrade as failed.
		outdated, _ := outdatedRefs(gitDir)
		return UpgradeResult{State: Finished, BackupDir: filepath.Join(gitDir, boardNamespace), Outdated: outdated}, nil
	case len(refs) == 0 && data == "":
		_ = repo.Close()
		// Informational: a failed listing leaves Outdated empty.
		outdated, _ := outdatedRefs(gitDir)
		return UpgradeResult{State: NothingToUpgrade, Outdated: outdated}, nil
	case len(refs) == 0:
		_ = repo.Close()
		if err := setBoardConfig(gitDir); err != nil {
			return UpgradeResult{}, err
		}
		// Informational: a failed listing leaves Outdated empty.
		outdated, _ := outdatedRefs(gitDir)
		return UpgradeResult{State: AlreadyOnBoard, Outdated: outdated}, nil
	}
	parent, err := firstParent(ctx, objects, staging)
	if err != nil {
		_ = repo.Close()
		return UpgradeResult{}, err
	}
	if data != "" && !resumable(data, staging, parent) {
		_ = repo.Close()
		return UpgradeResult{}, fmt.Errorf("%w:\n%s%s", ErrBoardBesideOldRefs, shownRefs(sortedKeys(refs)), leftoversHint(gitDir))
	}
	configured, err := localBoardConfig(gitDir)
	if err != nil {
		_ = repo.Close()
		return UpgradeResult{}, err
	}
	// The upgrader owns repo from here.
	u := &upgrader{ctx: ctx, dir: dir, gitDir: gitDir, composed: composed, objects: objects}
	return u.run(refs, planRun(data, staging, parent, configured))
}

// resumable reports whether an upgrade that switched refs/tasker/data to
// data can resume from the staging ref at staging, whose first parent is
// parent: staging is data itself, or a later resume's commit built on it.
func resumable(data, staging, parent repository.Hash) bool {
	return staging != "" && (staging == data || parent == data)
}

// runPlan is how a run starts, from the state an earlier run left.
type runPlan struct {
	// staging and board are refs/tasker/upgrade and refs/tasker/data, ""
	// for absent: the run replaces both by compare-and-swap.
	staging, board repository.Hash
	// base is the board commit, checked by an earlier run, whose entities
	// with no old ref now are carried over, and which becomes the staged
	// commit's parent; "" for none.
	base repository.Hash
	// backup is whether to take a backup: whenever refs/tasker/data does
	// not exist yet. The config alone cannot tell an earlier run's switch
	// is near: the user may have set it.
	backup bool
}

// planRun is the plan for a run that finds refs/tasker/data at data, the
// staging ref at staging with its first parent parent, and configured
// telling whether tasker.storage=board is in the repository's own config.
func planRun(data, staging, parent repository.Hash, configured bool) runPlan {
	p := runPlan{staging: staging, board: data}
	switch {
	case data != "":
		p.base = data
	case configured && parent != "":
		p.base = parent
	case configured:
		// refs/tasker/data was deleted after a switch. A late ref older
		// than the staged head still wins over it.
		p.base = staging
	}
	p.backup = staging == "" || data == ""
	return p
}

// upgradeRefs is what decides an upgrade's course: the old refs with their
// commits, and the commits of refs/tasker/data and refs/tasker/upgrade, ""
// for an absent ref.
func upgradeRefs(ctx context.Context, objects *repository.GoGitRepo) (refs map[string]repository.Hash, data, staging repository.Hash, err error) {
	if refs, err = oldRefHashes(ctx, objects); err != nil {
		return nil, "", "", fmt.Errorf("tasker: listing the old refs: %w", err)
	}
	if data, err = optionalRef(ctx, objects, boardRefNamespace, boardRefKey); err != nil {
		return nil, "", "", err
	}
	if staging, err = optionalRef(ctx, objects, boardRefNamespace, stagingRefKey); err != nil {
		return nil, "", "", err
	}
	return refs, data, staging, nil
}

// upgrader is one run of an upgrade on the old storage it opened.
type upgrader struct {
	ctx      context.Context
	dir      string
	gitDir   string
	composed *repository.ComposedRepo
	objects  *repository.GoGitRepo
	// old is the old storage's cache over composed, once open.
	old *Repo
}

// close releases the old storage; it is safe to call more than once.
func (u *upgrader) close() {
	if u.old != nil {
		_ = u.old.Close()
		u.old = nil
	} else if u.composed != nil {
		_ = u.composed.Close()
	}
	u.composed = nil
}

// run upgrades the old refs refs as plan says: steps 1–8, or 2–8 when an
// earlier run took a backup and the old storage has been refused since. With
// a base, it carries over the base board's entities that have no old ref now:
// an earlier run may have deleted their old refs before it stopped.
func (u *upgrader) run(refs map[string]repository.Hash, plan runPlan) (res UpgradeResult, err error) {
	defer u.close()
	ctx := u.ctx
	res.BackupDir = filepath.Join(u.gitDir, boardNamespace)

	// 1. Backup.
	if plan.backup {
		if res.Backup, err = backupOldRefs(u.gitDir, sortedKeys(refs)); err != nil {
			return UpgradeResult{}, err
		}
		if err := upgradeStep("backup"); err != nil {
			return res, err
		}
	}

	// 2. Merge.
	filter := &mergeFilter{RepoData: u.objects}
	u.composed.RepoData = filter
	old, err := openCache(u.composed, u.gitDir, func(string) repository.ChangeSource { return nil })
	u.composed = nil // closed by openCache on failure, by old otherwise
	if err != nil {
		return res, err
	}
	u.old = old
	if err := u.merge(filter); err != nil {
		return res, err
	}
	if err := upgradeStep("merge"); err != nil {
		return res, err
	}

	// 3. Convert, every head set before any ref is written.
	snapshot, err := oldRefHashes(ctx, u.objects)
	if err != nil {
		return res, fmt.Errorf("tasker: listing the old refs: %w", err)
	}
	local, remotes := splitOldRefs(snapshot)
	nodes := map[repository.Hash]repository.Hash{}
	root, err := convert(ctx, u.objects, u.gitDir, local, nodes)
	if err != nil {
		return res, err
	}
	prevTracking, earlier, err := u.earlierBoards(plan.base, remotes)
	if err != nil {
		return res, err
	}
	root, carried, err := carryOver(ctx, u.objects, root, earlier[""], local)
	if err != nil {
		return res, err
	}
	tracking := map[string]trackingPair{}
	for _, r := range sortedKeys(remotes) {
		troot, err := convert(ctx, u.objects, u.gitDir, remotes[r], nodes)
		if err != nil {
			return res, err
		}
		troot, tcarried, err := carryOver(ctx, u.objects, troot, earlier[r], remotes[r])
		if err != nil {
			return res, err
		}
		tracking[r] = trackingPair{heads: remotes[r], root: troot, nodes: nodes, carried: tcarried}
	}
	res.Tasks = len(local[bugsNamespace]) + len(carried[bugsNamespace])
	res.Identities = len(local["identities"]) + len(carried["identities"])
	staged, trackingCommits, err := u.writeBoards(root, plan, tracking, res.Tasks, res.Identities)
	if err != nil {
		return res, err
	}
	res.Remotes = sortedKeys(tracking)
	if err := upgradeStep("convert"); err != nil {
		return res, err
	}

	// 4. Parity check, on a fresh throwaway cache removed afterwards.
	categories, err := u.parity(nodes, carried, tracking)
	if err != nil {
		return res, err
	}
	res.Categories = categories
	res.Tasks -= categories
	if err := upgradeStep("parity"); err != nil {
		return res, err
	}

	// 5. Config.
	if err := setBoardConfig(u.gitDir); err != nil {
		return res, err
	}
	if err := upgradeStep("config"); err != nil {
		return res, err
	}

	// 6. Switch, from absent or, resuming, from the earlier board, with the
	// tracking boards in the same transaction: they always go with the board.
	switchCmd := refUpdate(boardRefName, staged, plan.board)
	for _, r := range sortedKeys(trackingCommits) {
		switchCmd += refUpdate(trackingRefName(r), trackingCommits[r], prevTracking[r])
	}
	for _, r := range sortedKeys(prevTracking) {
		if _, ok := trackingCommits[r]; !ok {
			// A remote that holds no old tracking refs now: an earlier
			// full run wrote its board, and nothing else does before sync.
			switchCmd += "delete " + trackingRefName(r) + " " + prevTracking[r].String() + "\n"
		}
	}
	if err := updateRefs(u.gitDir, switchCmd); err != nil {
		return res, fmt.Errorf("tasker: pointing %s at the converted board: %w", boardRefName, err)
	}
	if err := upgradeStep("switch"); err != nil {
		return res, err
	}

	// 7. Delete the old refs, all or none, each at its commit of step 3.
	var del strings.Builder
	for _, name := range sortedKeys(snapshot) {
		fmt.Fprintf(&del, "delete %s %s\n", name, snapshot[name])
	}
	if err := updateRefs(u.gitDir, del.String()); err != nil {
		// A ref that moved (an old binary still open wrote to it) fails
		// the whole transaction; anything else is git's own error.
		if moved := movedRefs(u.gitDir, snapshot); len(moved) > 0 {
			return res, fmt.Errorf("%w:\n%s", ErrOldStorageChanged, shownRefs(moved))
		}
		return res, fmt.Errorf("tasker: deleting the old refs: %w", err)
	}
	// The transaction only deletes refs it knows: one created since step 3
	// (an old binary still open) survives it. The staging ref stays, so a
	// rerun resumes: it converts the late refs and carries the board's other
	// entities over.
	if left, err := oldRefNames(u.gitDir); err != nil {
		return res, err
	} else if len(left) > 0 {
		return res, fmt.Errorf("%w:\n%s", ErrOldStorageChanged, shownRefs(left))
	}
	if err := upgradeStep("delete"); err != nil {
		return res, err
	}

	// 8. Finish.
	if err := finishUpgrade(u.gitDir, staged, staged); err != nil {
		return res, err
	}
	// Informational, and the refs are switched: a failed listing leaves
	// Outdated empty rather than report the finished upgrade as failed.
	res.Outdated, _ = outdatedRefs(u.gitDir)
	res.State = Upgraded
	return res, nil
}

// carriedHeads is the entities a resumed upgrade carries over from the
// board an earlier run wrote: namespace → key → head node.
type carriedHeads map[string]map[string]repository.Hash

// earlierBoards reads the tracking boards there are, remote → commit. Step 6
// writes them in one transaction with refs/tasker/data, so they belong to the
// board there. With base, a board commit an earlier run checked, it also
// returns the trees to carry entities over from: "" → base's tree, and each
// remote with a tracking board → its tree. Such a remote is added to remotes,
// with no old heads if it has no old tracking refs now, so its tracking board
// is rewritten, not dropped.
func (u *upgrader) earlierBoards(base repository.Hash, remotes map[string]oldHeads) (prev, trees map[string]repository.Hash, err error) {
	ns := boardRefNamespace + "/remotes"
	refs, err := u.objects.ListRefs(u.ctx, ns)
	if err != nil {
		return nil, nil, fmt.Errorf("tasker: listing refs/%s: %w", ns, err)
	}
	prev = map[string]repository.Hash{}
	for name, h := range refs {
		if r, key, _ := strings.Cut(name, "/"); key == boardRefKey {
			prev[r] = h
		}
	}
	if base == "" {
		return prev, nil, nil
	}
	trees = map[string]repository.Hash{}
	for _, r := range append([]string{""}, sortedKeys(prev)...) {
		h, name := base, boardRefName
		if r != "" {
			h, name = prev[r], trackingRefName(r)
		}
		c, err := u.objects.ReadCommit(u.ctx, h)
		if err != nil {
			return nil, nil, fmt.Errorf("tasker: reading %s: %w", name, err)
		}
		trees[r] = c.TreeHash
		if r != "" && remotes[r] == nil {
			remotes[r] = oldHeads{}
		}
	}
	return prev, trees, nil
}

// carryOver adds to the board tree root each entity of the earlier board tree
// earlier ("" for none) that has no old head in heads, at its earlier head,
// and returns the new root with the entities it carried. Those passed the
// parity check of the run that wrote earlier, and nodes are content-addressed,
// so their histories stay valid as they are. An entity that has an old head
// is not carried: the conversion of its old ref, the old storage's newer
// history, wins.
func carryOver(ctx context.Context, git *repository.GoGitRepo, root, earlier repository.Hash, heads oldHeads) (repository.Hash, carriedHeads, error) {
	carried := carriedHeads{}
	if earlier == "" {
		return root, carried, nil
	}
	for _, ns := range oldNamespaces {
		prev, err := boardHeads(ctx, git, "the earlier board", earlier, ns)
		if err != nil {
			return "", nil, err
		}
		for _, key := range sortedKeys(prev) {
			if _, ok := heads[ns][key]; ok {
				continue
			}
			if root, err = boardWithHead(ctx, git, root, ns, key, prev[key]); err != nil {
				return "", nil, fmt.Errorf("tasker: carrying %s/%s over: %w", ns, key, err)
			}
			if carried[ns] == nil {
				carried[ns] = map[string]repository.Hash{}
			}
			carried[ns][key] = prev[key]
		}
	}
	return root, carried, nil
}

// movedRefs lists, sorted, the old refs that are no longer at their commit
// in snapshot, or that are not in it at all. A failed listing returns nil.
func movedRefs(gitDir string, snapshot map[string]repository.Hash) []string {
	now, err := oldRefsNow(gitDir)
	if err != nil {
		return nil
	}
	var moved []string
	for name, h := range snapshot {
		if now[name] != h {
			moved = append(moved, name)
		}
	}
	for name := range now {
		if _, ok := snapshot[name]; !ok {
			moved = append(moved, name)
		}
	}
	slices.Sort(moved)
	return moved
}

// stagingRefName is refs/tasker/upgrade.
const stagingRefName = "refs/" + boardRefNamespace + "/" + stagingRefKey

// finishUpgrade is step 8 of an upgrade whose old refs are gone: it deletes
// the staging ref at staging. If refs/tasker/data is absent (board ""), it
// points it at staging first, in the same transaction; the config is set as
// for a board.
func finishUpgrade(gitDir string, board, staging repository.Hash) error {
	var cmds string
	if board == "" {
		cmds = "create " + boardRefName + " " + staging.String() + "\n"
	}
	cmds += "delete " + stagingRefName + " " + staging.String() + "\n"
	if err := updateRefs(gitDir, cmds); err != nil {
		return fmt.Errorf("tasker: finishing the upgrade at %s: %w", stagingRefName, err)
	}
	return setBoardConfig(gitDir)
}

// leftoversHint is the way out for old refs beside a finished board. The
// upgrade's backup holds only the refs it found, so a later one is bundled
// before it is deleted.
func leftoversHint(gitDir string) string {
	return "If these are leftovers, delete them with git update-ref -d <ref>; " +
		"to keep them, run git bundle create <file> <ref> first. " +
		"The backup from tasker upgrade is in " + filepath.Join(gitDir, boardNamespace) +
		"; it holds only the refs the upgrade found."
}

// mergeFilter is the old storage's git data with the tracking refs of skipped
// entities, and the refs that are not old refs, hidden, so git-bug's merge
// leaves them alone.
type mergeFilter struct {
	repository.RepoData
	// skip is namespace → keys.
	skip map[string]map[string]bool
}

func (f *mergeFilter) ListTrackingRefs(ctx context.Context, remote string, namespace string) (map[string]repository.Hash, error) {
	refs, err := f.RepoData.ListTrackingRefs(ctx, remote, namespace)
	if err != nil {
		return refs, err
	}
	for key := range refs {
		// git-bug would fail to merge a branch named like an old ref.
		if f.skip[namespace][key] || !isOldRef("refs/remotes/"+remote+"/"+namespace+"/"+key) {
			delete(refs, key)
		}
	}
	return refs, nil
}

// merge merges each remote's old tracking refs into the local old refs, as a
// git-bug pull would, except for the entities whose local copy cannot be read:
// those are converted as they are. Any other entity that fails to merge fails
// the upgrade, naming them all; the merges that succeeded stay.
func (u *upgrader) merge(filter *mergeFilter) error {
	_, unreadable, err := u.old.Snapshots()
	if err != nil {
		return err
	}
	filter.skip = map[string]map[string]bool{bugsNamespace: {}, "identities": {}}
	for _, t := range unreadable {
		filter.skip[bugsNamespace][t.ID] = true
	}
	ids, err := u.objects.ListRefs(u.ctx, "identities")
	if err != nil {
		return fmt.Errorf("tasker: listing the old identities: %w", err)
	}
	for key := range ids {
		if _, err := u.old.cache.Identities().Resolve(u.ctx, entity.Id(key)); err != nil {
			filter.skip["identities"][key] = true
		}
	}
	remotes, err := oldTracking(u.ctx, u.old)
	if err != nil {
		return err
	}
	if len(remotes) > 0 {
		if err := u.checkUserIdentity(); err != nil {
			return err
		}
	}
	var failed []string
	for _, r := range sortedKeys(remotes) {
		for res := range u.old.cache.MergeAll(u.ctx, r) {
			switch {
			case res.Err != nil:
				failed = append(failed, mergeFailure(r, remotes[r], res.Id, res.Err.Error()))
			case res.Status == entity.MergeStatusInvalid || res.Status == entity.MergeStatusError:
				failed = append(failed, mergeFailure(r, remotes[r], res.Id, res.Reason))
			}
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("tasker: merging the old tracking refs failed:\n  %s\n"+
			"To upgrade without them, delete those tracking refs with git update-ref -d <ref> "+
			"and run tasker upgrade again; the next fetch brings them back.",
			strings.Join(failed, "\n  "))
	}
	return nil
}

// checkUserIdentity fails, naming the identity and the ways out, when
// git-bug.identity is set but the old storage cannot read it: git-bug's merge
// needs it, and would stop without saying which identity or what to do.
func (u *upgrader) checkUserIdentity() error {
	_, err := u.old.cache.GetUserIdentity(u.ctx)
	if err == nil || errors.Is(err, gbidentity.ErrNoIdentitySet) {
		return nil
	}
	// A failed config read yields no ids; the message then names none.
	ids, _ := gitRun(u.gitDir, "", "config", "--get-all", "git-bug.identity")
	return userIdentityError(strings.Fields(ids), err)
}

// userIdentityError is checkUserIdentity's error for err, naming ids, the
// values of git-bug.identity: several set reads differently from one the old
// storage cannot read.
func userIdentityError(ids []string, err error) error {
	if errors.Is(err, gbidentity.ErrMultipleIdentitiesSet) {
		listed := ""
		if len(ids) > 0 {
			listed = " (" + strings.Join(ids, ", ") + ")"
		}
		return fmt.Errorf("tasker: git-bug.identity is set more than once%s, "+
			"and merging the remotes' tasks needs one: %w\n"+
			"Keep one with git config --unset-all git-bug.identity and git config git-bug.identity <id>, "+
			"then run tasker upgrade again.", listed, err)
	}
	named := ""
	if len(ids) > 0 {
		named = " " + strings.Join(ids, ", ")
	}
	return fmt.Errorf("tasker: cannot read your git-bug identity%s (git-bug.identity), "+
		"which merging the remotes' tasks needs: %w\n"+
		"Repair it, or run git config --unset git-bug.identity and tasker upgrade again.",
		named, err)
}

// mergeFailure names the tracking ref of remote whose entity id failed to
// merge, found in heads, the remote's old heads: "<ref>: <reason>". With no
// id, or one heads lacks, it names the remote and the id instead.
func mergeFailure(remote string, heads oldHeads, id entity.Id, reason string) string {
	if id == "" {
		return remote + ": " + reason
	}
	for _, ns := range oldNamespaces {
		if _, ok := heads[ns][id.String()]; ok {
			return "refs/remotes/" + remote + "/" + ns + "/" + id.String() + ": " + reason
		}
	}
	return remote + " " + id.String() + ": " + reason
}

// splitOldRefs sorts the old refs by full name into the local heads and
// each remote's tracking heads. A name that is not an old ref is left out.
func splitOldRefs(refs map[string]repository.Hash) (local oldHeads, remotes map[string]oldHeads) {
	local = oldHeads{}
	for _, ns := range oldNamespaces {
		local[ns] = map[string]repository.Hash{}
	}
	remotes = map[string]oldHeads{}
	for name, h := range refs {
		r, ns, key, ok := parseOldRef(name)
		if !ok {
			continue
		}
		heads := local
		if r != "" {
			if remotes[r] == nil {
				remotes[r] = oldHeads{}
			}
			heads = remotes[r]
		}
		if heads[ns] == nil {
			heads[ns] = map[string]repository.Hash{}
		}
		heads[ns][key] = h
	}
	return local, remotes
}

// writeBoards commits the converted board root, with plan's base as its
// parent, and points refs/tasker/upgrade at it, replacing plan's staging. It
// commits each remote's tracking board too, returning remote → commit; step
// 6 points the tracking refs at them.
func (u *upgrader) writeBoards(root repository.Hash, plan runPlan, tracking map[string]trackingPair, tasks, identities int) (repository.Hash, map[string]repository.Hash, error) {
	ctx := u.ctx
	who, err := readIdentity(u.dir)
	if err != nil {
		return "", nil, err
	}
	commits := map[string]repository.Hash{}
	for _, r := range sortedKeys(tracking) {
		ref := openBoardRefAt(u.objects, u.gitDir, u.dir, boardRefNamespace+"/remotes/"+r, boardRefKey)
		heads, carried := tracking[r].heads, tracking[r].carried
		msg := fmt.Sprintf("tasker upgrade: %d tasks, %d identities from the old tracking refs of %s\n",
			len(heads[bugsNamespace])+len(carried[bugsNamespace]), len(heads["identities"])+len(carried["identities"]), r)
		if commits[r], err = ref.commit(ctx, tracking[r].root, "", msg, who); err != nil {
			return "", nil, err
		}
	}
	ref := openBoardRefAt(u.objects, u.gitDir, u.dir, boardRefNamespace, stagingRefKey)
	msg := fmt.Sprintf("tasker upgrade: %d tasks, %d identities from the old storage\n", tasks, identities)
	staged, err := ref.commit(ctx, root, plan.base, msg, who)
	if err != nil {
		return "", nil, err
	}
	if err := ref.move(ctx, plan.staging, staged); err != nil {
		return "", nil, fmt.Errorf("tasker: writing %s: %w", ref.name(), err)
	}
	return staged, commits, nil
}

// trackingRefName is remote r's tracking board ref.
func trackingRefName(r string) string {
	return "refs/" + boardRefNamespace + "/remotes/" + r + "/" + boardRefKey
}

// refUpdate is the update-ref command moving ref from prev ("" for absent)
// to next.
func refUpdate(ref string, next, prev repository.Hash) string {
	if prev == "" {
		return "create " + ref + " " + next.String() + "\n"
	}
	return "update " + ref + " " + next.String() + " " + prev.String() + "\n"
}

// parity checks the staged board against the old storage, on a fresh cache in
// <gitdir>/tasker-upgrade. Pass or fail, it closes both storages and then
// removes that cache. It returns how many of the staged board's tasks are
// categories.
func (u *upgrader) parity(nodes map[repository.Hash]repository.Hash, carried carriedHeads, tracking map[string]trackingPair) (categories int, err error) {
	cacheDir := filepath.Join(u.gitDir, upgradeCacheNamespace)
	if err := os.RemoveAll(cacheDir); err != nil {
		return 0, fmt.Errorf("tasker: removing a stale %s: %w", cacheDir, err)
	}
	at := func(git *repository.GoGitRepo, gitDir, configDir string) *boardRef {
		return openBoardRefAt(git, gitDir, configDir, boardRefNamespace, stagingRefKey)
	}
	err = func() error {
		staged, err := openBoard(u.dir, at, upgradeCacheNamespace)
		if err != nil {
			return err
		}
		defer func() { _ = staged.Close() }()
		if err := checkParity(u.ctx, u.old, staged, nodes, carried, tracking); err != nil {
			return err
		}
		snaps, _, err := staged.Snapshots()
		if err != nil {
			return err
		}
		for _, snap := range snaps {
			if slices.Contains(snap.Labels, task.KindPrefix+task.KindCategory) {
				categories++
			}
		}
		return nil
	}()
	u.close()
	if rmErr := os.RemoveAll(cacheDir); rmErr != nil && err == nil {
		err = fmt.Errorf("tasker: removing %s: %w", cacheDir, rmErr)
	}
	return categories, err
}

// firstParent is the first parent of commit h, "" for none or for h "".
func firstParent(ctx context.Context, git *repository.GoGitRepo, h repository.Hash) (repository.Hash, error) {
	if h == "" {
		return "", nil
	}
	c, err := git.ReadCommit(ctx, h)
	if err != nil {
		return "", fmt.Errorf("tasker: reading %s: %w", h, err)
	}
	if len(c.Parents) == 0 {
		return "", nil
	}
	return c.Parents[0], nil
}

// localBoardConfig reports whether the repository's own config has
// tasker.storage=board as its last value.
func localBoardConfig(gitDir string) (bool, error) {
	out, err := gitRun(gitDir, "", "config", "--local", "--get-all", "tasker.storage")
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return false, fmt.Errorf("tasker: reading tasker.storage: %w", err)
	}
	values := strings.Fields(out)
	return len(values) > 0 && values[len(values)-1] == "board", nil
}

// optionalRef is the commit refs/<ns>/<key> points at, "" when it is absent.
func optionalRef(ctx context.Context, git *repository.GoGitRepo, ns, key string) (repository.Hash, error) {
	h, err := git.ResolveRef(ctx, ns, key)
	if errors.Is(err, repository.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("tasker: reading refs/%s/%s: %w", ns, key, err)
	}
	return h, nil
}

// bundleHook runs after git has bundled the backup to tmpPath, before the
// rename. An error stops the backup there. Tests only.
var bundleHook = func(tmpPath string) error { return nil }

// backupOldRefs bundles refs into <gitdir>/tasker/backup-<UTC time>.bundle
// and returns its path. It never replaces a file: when that name is taken it
// adds -2, -3, …. The bundle is written under a temporary name in the same
// folder (so on the same volume) and renamed once git has finished and closed
// it, so an interrupted run leaves no backup-*.bundle that is not whole. The
// backup-*.tmp files such a run left, and the backup-*.tmp.lock files git
// bundle left beside them, are removed first.
func backupOldRefs(gitDir string, refs []string) (string, error) {
	folder := filepath.Join(gitDir, boardNamespace)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", fmt.Errorf("tasker: creating %s: %w", folder, err)
	}
	// Matched by name, not globbed over the whole path: the git dir may hold
	// [, * or ?, which Glob would read as pattern characters.
	entries, err := os.ReadDir(folder)
	if err != nil {
		return "", fmt.Errorf("tasker: listing %s: %w", folder, err)
	}
	for _, e := range entries {
		tmp, _ := filepath.Match("backup-*.tmp", e.Name())
		lock, _ := filepath.Match("backup-*.tmp.lock", e.Name())
		if !tmp && !lock {
			continue
		}
		f := filepath.Join(folder, e.Name())
		if err := os.Remove(f); err != nil {
			return "", fmt.Errorf("tasker: removing the unfinished backup %s: %w", f, err)
		}
	}
	stamp := time.Now().UTC().Format("20060102-150405")
	tmp, err := os.CreateTemp(folder, "backup-"+stamp+"-*.tmp")
	if err != nil {
		return "", fmt.Errorf("tasker: creating the backup in %s: %w", folder, err)
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("tasker: creating the backup %s: %w", tmpPath, err)
	}
	stdin := strings.Join(refs, "\n") + "\n"
	if _, err := gitRun(gitDir, stdin, "bundle", "create", "--quiet", tmpPath, "--stdin"); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("tasker: backing up the old refs: %w", err)
	}
	if err := bundleHook(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	// The final name is claimed with O_EXCL, so no file is replaced; the
	// rename then moves the bundle over the empty file just claimed.
	path, err := reserveBackup(folder, stamp)
	if err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		_ = os.Remove(path)
		return "", fmt.Errorf("tasker: renaming the backup to %s: %w", path, err)
	}
	return path, nil
}

// reserveBackup creates an empty file backup-<stamp>.bundle in folder, or
// backup-<stamp>-<n>.bundle for the first n from 2 whose name is free, and
// returns its path.
func reserveBackup(folder, stamp string) (string, error) {
	for n := 1; ; n++ {
		name := "backup-" + stamp + ".bundle"
		if n > 1 {
			name = fmt.Sprintf("backup-%s-%d.bundle", stamp, n)
		}
		path := filepath.Join(folder, name)
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("tasker: creating the backup %s: %w", path, err)
		}
		if err := f.Close(); err != nil {
			return "", fmt.Errorf("tasker: creating the backup %s: %w", path, err)
		}
		return path, nil
	}
}

// oldRefNames lists the old refs as git sees them now, sorted.
func oldRefNames(gitDir string) ([]string, error) {
	refs, err := oldRefsNow(gitDir)
	if err != nil {
		return nil, err
	}
	return sortedKeys(refs), nil
}

// oldRefsNow is the refs oldRefHashes lists, with their commits, as git sees
// them now, read without the old storage open.
func oldRefsNow(gitDir string) (map[string]repository.Hash, error) {
	return refsUnderOld(gitDir, isOldRef)
}

// outdatedRefs lists, sorted, the refs in git-bug's outdated id format: a
// name that is not an old ref but would be one with a 40-hex key, such as
// refs/bugs/<40-hex> or refs/remotes/<r>/identities/<40-hex>.
func outdatedRefs(gitDir string) ([]string, error) {
	refs, err := refsUnderOld(gitDir, isOutdatedRef)
	if err != nil {
		return nil, err
	}
	return sortedKeys(refs), nil
}

// isOutdatedRef reports whether the full ref name is an old ref in git-bug's
// outdated id format (see outdatedRefs).
func isOutdatedRef(name string) bool {
	if isOldRef(name) {
		return false
	}
	i := strings.LastIndex(name, "/")
	key := name[i+1:]
	if len(key) != 40 || strings.Trim(key, "0123456789abcdef") != "" {
		return false
	}
	// Standing in a 64-hex key makes it an old ref when the rest fits.
	return isOldRef(name[:i+1] + strings.Repeat("0", 64))
}

// refsUnderOld is the refs under the old storage's prefixes that keep
// accepts, with their commits, as git sees them now.
func refsUnderOld(gitDir string, keep func(name string) bool) (map[string]repository.Hash, error) {
	out, err := gitRun(gitDir, "", "for-each-ref", "--format=%(objectname) %(refname)", "refs/bugs/", "refs/identities/", "refs/remotes/")
	if err != nil {
		return nil, fmt.Errorf("tasker: listing the old refs: %w", err)
	}
	refs := map[string]repository.Hash{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		hash, name, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if keep(name) {
			refs[name] = repository.Hash(hash)
		}
	}
	return refs, nil
}

// setBoardConfig sets tasker.storage=board in the repository's own config,
// unless it is already there.
func setBoardConfig(gitDir string) error {
	if set, err := localBoardConfig(gitDir); err != nil || set {
		return err
	}
	if _, err := gitRun(gitDir, "", "config", "--local", "--replace-all", "tasker.storage", "board"); err != nil {
		return fmt.Errorf("tasker: setting tasker.storage=board: %w", err)
	}
	return nil
}

// updateRefs runs the update-ref commands of cmds as one transaction: every
// one of them happens, or none does.
func updateRefs(gitDir, cmds string) error {
	_, err := gitRun(gitDir, "start\n"+cmds+"prepare\ncommit\n", "update-ref", "--stdin")
	return err
}

// gitRun runs git on gitDir with stdin, returning its standard output.
func gitRun(gitDir, stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"--git-dir=" + gitDir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
