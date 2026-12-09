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

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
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
)

// UpgradeResult is what an upgrade converted: the local tasks and identities,
// the remotes given a tracking board (sorted), and the backup bundle's path.
type UpgradeResult struct {
	State             UpgradeState
	Tasks, Identities int
	Remotes           []string
	Backup            string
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
		return UpgradeResult{State: AlreadyOnBoard}, nil
	case len(refs) == 0 && data == "":
		_ = repo.Close()
		return UpgradeResult{State: NothingToUpgrade}, nil
	case len(refs) == 0:
		_ = repo.Close()
		if err := setBoardConfig(gitDir); err != nil {
			return UpgradeResult{}, err
		}
		return UpgradeResult{State: AlreadyOnBoard}, nil
	case data != "" && staging != data:
		err = fmt.Errorf("%w:\n%s%s", ErrBoardBesideOldRefs, shownRefs(sortedKeys(refs)), leftoversHint(gitDir))
	default:
		// A full run, or with data at staging, a resumed one. The upgrader
		// owns repo from here.
		u := &upgrader{ctx: ctx, dir: dir, gitDir: gitDir, composed: composed, objects: objects}
		return u.run(refs, staging, data)
	}
	_ = repo.Close()
	return UpgradeResult{}, err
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

// run upgrades the old refs refs, with the leftover staging ref at staging
// ("" for none) replaced. With board "" it is a full run, steps 1–8. With
// board at staging (an earlier run switched refs/tasker/data but stopped
// before finishing) it resumes: steps 2–8, moving refs/tasker/data on from
// board.
func (u *upgrader) run(refs map[string]repository.Hash, staging, board repository.Hash) (res UpgradeResult, err error) {
	defer u.close()
	ctx := u.ctx

	// 1. Backup, which a resumed run took already.
	if board == "" {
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
	root, err := convert(ctx, u.objects, local, nodes)
	if err != nil {
		return res, err
	}
	tracking := map[string]trackingPair{}
	for _, r := range sortedKeys(remotes) {
		troot, err := convert(ctx, u.objects, remotes[r], nodes)
		if err != nil {
			return res, err
		}
		tracking[r] = trackingPair{heads: remotes[r], root: troot, nodes: nodes}
	}
	res.Tasks, res.Identities = len(local[bugsNamespace]), len(local["identities"])
	staged, err := u.writeBoards(root, staging, tracking, res.Tasks, res.Identities)
	if err != nil {
		return res, err
	}
	res.Remotes = sortedKeys(tracking)
	if err := upgradeStep("convert"); err != nil {
		return res, err
	}

	// 4. Parity check, on a fresh throwaway cache removed afterwards.
	if err := u.parity(nodes, tracking); err != nil {
		return res, err
	}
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

	// 6. Switch, from absent or, resuming, from the earlier staging commit.
	switchCmd := "create " + boardRefName + " " + staged.String() + "\n"
	if board != "" {
		switchCmd = "update " + boardRefName + " " + staged.String() + " " + board.String() + "\n"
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
	// (an old binary still open) survives it. A resumed run converts the old
	// refs alone, so the deleted ones are put back first: with every old ref
	// beside the staging ref the board points at, a rerun resumes and
	// converts them all.
	if left, err := oldRefNames(u.gitDir); err != nil {
		return res, err
	} else if len(left) > 0 {
		if err := restoreOldRefs(u.gitDir, snapshot); err != nil {
			return res, err
		}
		return res, fmt.Errorf("%w:\n%s", ErrOldStorageChanged, shownRefs(left))
	}
	if err := upgradeStep("delete"); err != nil {
		return res, err
	}

	// 8. Finish.
	if err := finishUpgrade(u.gitDir, staged, staged); err != nil {
		return res, err
	}
	res.State = Upgraded
	return res, nil
}

// restoreOldRefs creates again, at its commit in snapshot, each old ref of
// snapshot that is absent now, in one transaction.
func restoreOldRefs(gitDir string, snapshot map[string]repository.Hash) error {
	now, err := oldRefsNow(gitDir)
	if err != nil {
		return err
	}
	var cmds strings.Builder
	for _, name := range sortedKeys(snapshot) {
		if _, ok := now[name]; !ok {
			fmt.Fprintf(&cmds, "create %s %s\n", name, snapshot[name])
		}
	}
	if cmds.Len() == 0 {
		return nil
	}
	if err := updateRefs(gitDir, cmds.String()); err != nil {
		return fmt.Errorf("%w; putting back the deleted old refs failed: %w", ErrOldStorageChanged, err)
	}
	return nil
}

// movedRefs lists, sorted, the old refs that are no longer at their commit
// in snapshot, or that are not in it at all; nil if they cannot be read.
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

// leftoversHint is the way out for old refs beside a finished board.
func leftoversHint(gitDir string) string {
	return "The board already exists. If these are leftovers, delete them with\n" +
		"git update-ref -d <ref>; the backup from tasker upgrade is in " +
		filepath.Join(gitDir, boardNamespace) + string(filepath.Separator) + "."
}

// mergeFilter is the old storage's git data with the tracking refs of skipped
// entities hidden, so git-bug's merge leaves those entities alone.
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
		if f.skip[namespace][key] {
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
	var failed []string
	for _, r := range sortedKeys(remotes) {
		for res := range u.old.cache.MergeAll(u.ctx, r) {
			switch {
			case res.Err != nil:
				failed = append(failed, mergeFailure(r, res.Id, res.Err.Error()))
			case res.Status == entity.MergeStatusInvalid || res.Status == entity.MergeStatusError:
				failed = append(failed, mergeFailure(r, res.Id, res.Reason))
			}
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("tasker: merging the old tracking refs failed:\n  %s", strings.Join(failed, "\n  "))
	}
	return nil
}

func mergeFailure(remote string, id entity.Id, reason string) string {
	if id == "" {
		return remote + ": " + reason
	}
	return remote + " " + id.String() + ": " + reason
}

// splitOldRefs sorts the old refs by full name into the local heads and
// each remote's tracking heads.
func splitOldRefs(refs map[string]repository.Hash) (local oldHeads, remotes map[string]oldHeads) {
	local = oldHeads{}
	for _, ns := range oldNamespaces {
		local[ns] = map[string]repository.Hash{}
	}
	remotes = map[string]oldHeads{}
	for name, h := range refs {
		rest := strings.TrimPrefix(name, "refs/")
		heads := local
		if tail, ok := strings.CutPrefix(rest, "remotes/"); ok {
			r, after, _ := strings.Cut(tail, "/")
			if remotes[r] == nil {
				remotes[r] = oldHeads{}
			}
			heads, rest = remotes[r], after
		}
		ns, key, _ := strings.Cut(rest, "/")
		if heads[ns] == nil {
			heads[ns] = map[string]repository.Hash{}
		}
		heads[ns][key] = h
	}
	return local, remotes
}

// writeBoards commits the converted board root and points refs/tasker/upgrade
// at it, replacing staging, then writes each remote's tracking board to
// refs/tasker/remotes/<r>/data, replacing what is there, and deletes the
// tracking boards of other remotes. It returns the staged commit.
func (u *upgrader) writeBoards(root, staging repository.Hash, tracking map[string]trackingPair, tasks, identities int) (repository.Hash, error) {
	ctx := u.ctx
	who, err := readIdentity(u.dir)
	if err != nil {
		return "", err
	}
	ref := openBoardRefAt(u.objects, u.gitDir, u.dir, boardRefNamespace, stagingRefKey)
	msg := fmt.Sprintf("tasker upgrade: %d tasks, %d identities from the old storage\n", tasks, identities)
	staged, err := ref.commit(ctx, root, "", msg, who)
	if err != nil {
		return "", err
	}
	if err := ref.move(ctx, staging, staged); err != nil {
		return "", fmt.Errorf("tasker: writing %s: %w", ref.name(), err)
	}
	for _, r := range sortedKeys(tracking) {
		ns := boardRefNamespace + "/remotes/" + r
		ref := openBoardRefAt(u.objects, u.gitDir, u.dir, ns, boardRefKey)
		prev, err := optionalRef(ctx, u.objects, ns, boardRefKey)
		if err != nil {
			return "", err
		}
		heads := tracking[r].heads
		msg := fmt.Sprintf("tasker upgrade: %d tasks, %d identities from the old tracking refs of %s\n",
			len(heads[bugsNamespace]), len(heads["identities"]), r)
		commit, err := ref.commit(ctx, tracking[r].root, "", msg, who)
		if err != nil {
			return "", err
		}
		if err := ref.move(ctx, prev, commit); err != nil {
			return "", fmt.Errorf("tasker: writing %s: %w", ref.name(), err)
		}
	}
	return staged, u.dropStaleTracking(tracking)
}

// dropStaleTracking deletes, each at the commit it was read at, the tracking
// boards of remotes that hold no old tracking refs now: an earlier run wrote
// them, and nothing else does before sync.
func (u *upgrader) dropStaleTracking(tracking map[string]trackingPair) error {
	ns := boardRefNamespace + "/remotes"
	refs, err := u.objects.ListRefs(u.ctx, ns)
	if err != nil {
		return fmt.Errorf("tasker: listing refs/%s: %w", ns, err)
	}
	var del strings.Builder
	for _, name := range sortedKeys(refs) {
		r, key, _ := strings.Cut(name, "/")
		if _, ok := tracking[r]; ok || key != boardRefKey {
			continue
		}
		fmt.Fprintf(&del, "delete refs/%s/%s %s\n", ns, name, refs[name])
	}
	if del.Len() == 0 {
		return nil
	}
	if err := updateRefs(u.gitDir, del.String()); err != nil {
		return fmt.Errorf("tasker: deleting stale tracking boards: %w", err)
	}
	return nil
}

// parity checks the staged board against the old storage, on a fresh cache in
// <gitdir>/tasker-upgrade. Pass or fail, it closes both storages and then
// removes that cache.
func (u *upgrader) parity(nodes map[repository.Hash]repository.Hash, tracking map[string]trackingPair) error {
	cacheDir := filepath.Join(u.gitDir, upgradeCacheNamespace)
	if err := os.RemoveAll(cacheDir); err != nil {
		return fmt.Errorf("tasker: removing a stale %s: %w", cacheDir, err)
	}
	at := func(git *repository.GoGitRepo, gitDir, configDir string) *boardRef {
		return openBoardRefAt(git, gitDir, configDir, boardRefNamespace, stagingRefKey)
	}
	err := func() error {
		staged, err := openBoard(u.dir, at, upgradeCacheNamespace)
		if err != nil {
			return err
		}
		defer func() { _ = staged.Close() }()
		return checkParity(u.ctx, u.old, staged, nodes, tracking)
	}()
	u.close()
	if rmErr := os.RemoveAll(cacheDir); rmErr != nil && err == nil {
		err = fmt.Errorf("tasker: removing %s: %w", cacheDir, rmErr)
	}
	return err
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

// backupOldRefs bundles refs into <gitdir>/tasker/backup-<UTC time>.bundle
// and returns its path. It never replaces a file: when that name is taken it
// adds -2, -3, ….
func backupOldRefs(gitDir string, refs []string) (string, error) {
	folder := filepath.Join(gitDir, boardNamespace)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", fmt.Errorf("tasker: creating %s: %w", folder, err)
	}
	path, err := reserveBackup(folder, time.Now().UTC().Format("20060102-150405"))
	if err != nil {
		return "", err
	}
	stdin := strings.Join(refs, "\n") + "\n"
	if _, err := gitRun(gitDir, stdin, "bundle", "create", "--quiet", path, "--stdin"); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("tasker: backing up the old refs: %w", err)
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
		rest := strings.TrimPrefix(name, "refs/")
		if tail, ok := strings.CutPrefix(rest, "remotes/"); ok {
			parts := strings.SplitN(tail, "/", 3)
			if len(parts) != 3 || !slices.Contains(oldNamespaces, parts[1]) {
				continue
			}
		}
		refs[name] = repository.Hash(hash)
	}
	return refs, nil
}

// setBoardConfig sets tasker.storage=board in the repository's own config,
// unless it is already there.
func setBoardConfig(gitDir string) error {
	out, err := gitRun(gitDir, "", "config", "--local", "--get-all", "tasker.storage")
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return fmt.Errorf("tasker: reading tasker.storage: %w", err)
	}
	values := strings.Fields(out)
	if len(values) > 0 && values[len(values)-1] == "board" {
		return nil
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
