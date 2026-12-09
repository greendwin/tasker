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
	"os"
	"os/exec"
	"path/filepath"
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

var ErrBoardBesideOldRefs = errors.New("tasker: a board already exists beside old refs")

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
		err = errors.New("tasker: an interrupted upgrade left refs/tasker/upgrade; finishing it is not built yet")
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
		err = fmt.Errorf("%w:\n%s"+
			"If these are leftovers, delete them with git update-ref -d <ref>; the backup\n"+
			"from tasker upgrade is in %s.",
			ErrBoardBesideOldRefs, shownRefs(sortedKeys(refs)), filepath.Join(gitDir, boardNamespace))
	case data != "":
		err = errors.New("tasker: an interrupted upgrade left refs/tasker/upgrade at the board; resuming it is not built yet")
	default:
		// The upgrader owns repo from here.
		u := &upgrader{ctx: ctx, dir: dir, gitDir: gitDir, composed: composed, objects: objects}
		return u.run(refs, staging)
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

// run is a full upgrade, steps 1–8, of the old refs refs, with the leftover
// staging ref at staging ("" for none) replaced.
func (u *upgrader) run(refs map[string]repository.Hash, staging repository.Hash) (res UpgradeResult, err error) {
	defer u.close()
	ctx := u.ctx

	// 1. Backup.
	if res.Backup, err = backupOldRefs(u.gitDir, sortedKeys(refs)); err != nil {
		return UpgradeResult{}, err
	}
	if err := upgradeStep("backup"); err != nil {
		return UpgradeResult{}, err
	}

	// 2. Merge.
	filter := &mergeFilter{RepoData: u.objects}
	u.composed.RepoData = filter
	old, err := openCache(u.composed, u.gitDir, func(string) repository.ChangeSource { return nil })
	u.composed = nil // closed by openCache on failure, by old otherwise
	if err != nil {
		return UpgradeResult{}, err
	}
	u.old = old
	if err := u.merge(filter); err != nil {
		return UpgradeResult{}, err
	}
	if err := upgradeStep("merge"); err != nil {
		return UpgradeResult{}, err
	}

	// 3. Convert, every head set before any ref is written.
	snapshot, err := oldRefHashes(ctx, u.objects)
	if err != nil {
		return UpgradeResult{}, fmt.Errorf("tasker: listing the old refs: %w", err)
	}
	local, remotes := splitOldRefs(snapshot)
	nodes := map[repository.Hash]repository.Hash{}
	root, err := convert(ctx, u.objects, local, nodes)
	if err != nil {
		return UpgradeResult{}, err
	}
	tracking := map[string]trackingPair{}
	for _, r := range sortedKeys(remotes) {
		troot, err := convert(ctx, u.objects, remotes[r], nodes)
		if err != nil {
			return UpgradeResult{}, err
		}
		tracking[r] = trackingPair{heads: remotes[r], root: troot, nodes: nodes}
	}
	res.Tasks, res.Identities = len(local[bugsNamespace]), len(local["identities"])
	staged, err := u.writeBoards(root, staging, tracking, res.Tasks, res.Identities)
	if err != nil {
		return UpgradeResult{}, err
	}
	res.Remotes = sortedKeys(tracking)
	if err := upgradeStep("convert"); err != nil {
		return UpgradeResult{}, err
	}

	// 4. Parity check, on a fresh throwaway cache removed afterwards.
	if err := u.parity(nodes, tracking); err != nil {
		return UpgradeResult{}, err
	}
	if err := upgradeStep("parity"); err != nil {
		return UpgradeResult{}, err
	}

	// 5. Config.
	if err := setBoardConfig(u.gitDir); err != nil {
		return UpgradeResult{}, err
	}
	if err := upgradeStep("config"); err != nil {
		return UpgradeResult{}, err
	}

	// 6. Switch.
	if err := updateRefs(u.gitDir, "create "+boardRefName+" "+staged.String()+"\n"); err != nil {
		return UpgradeResult{}, fmt.Errorf("tasker: pointing %s at the converted board: %w", boardRefName, err)
	}
	if err := upgradeStep("switch"); err != nil {
		return UpgradeResult{}, err
	}

	// 7. Delete the old refs, all or none, each at its commit of step 3.
	var del strings.Builder
	for _, name := range sortedKeys(snapshot) {
		fmt.Fprintf(&del, "delete %s %s\n", name, snapshot[name])
	}
	if err := updateRefs(u.gitDir, del.String()); err != nil {
		return UpgradeResult{}, fmt.Errorf("tasker: deleting the old refs: %w", err)
	}
	if err := upgradeStep("delete"); err != nil {
		return UpgradeResult{}, err
	}

	// 8. Finish.
	stagingName := "refs/" + boardRefNamespace + "/" + stagingRefKey
	if err := updateRefs(u.gitDir, "delete "+stagingName+" "+staged.String()+"\n"); err != nil {
		return UpgradeResult{}, fmt.Errorf("tasker: deleting %s: %w", stagingName, err)
	}
	res.State = Upgraded
	return res, nil
}

// mergeFilter is the old storage's git data with the tracking refs of skipped
// tasks hidden, so git-bug's merge leaves those tasks alone.
type mergeFilter struct {
	repository.RepoData
	skip map[string]bool
}

func (f *mergeFilter) ListTrackingRefs(ctx context.Context, remote string, namespace string) (map[string]repository.Hash, error) {
	refs, err := f.RepoData.ListTrackingRefs(ctx, remote, namespace)
	if err != nil || namespace != bugsNamespace {
		return refs, err
	}
	for key := range refs {
		if f.skip[key] {
			delete(refs, key)
		}
	}
	return refs, nil
}

// merge merges each remote's old tracking refs into the local old refs, as a
// git-bug pull would, except for the tasks whose local copy cannot be read:
// those are converted as they are. Any other entity that fails to merge fails
// the upgrade, naming them all; the merges that succeeded stay.
func (u *upgrader) merge(filter *mergeFilter) error {
	_, unreadable, err := u.old.Snapshots()
	if err != nil {
		return err
	}
	filter.skip = map[string]bool{}
	for _, t := range unreadable {
		filter.skip[t.ID] = true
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
// refs/tasker/remotes/<r>/data, replacing what is there. It returns the
// staged commit.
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
	return staged, nil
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
// and returns its path.
func backupOldRefs(gitDir string, refs []string) (string, error) {
	folder := filepath.Join(gitDir, boardNamespace)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", fmt.Errorf("tasker: creating %s: %w", folder, err)
	}
	path := filepath.Join(folder, "backup-"+time.Now().UTC().Format("20060102-150405")+".bundle")
	stdin := strings.Join(refs, "\n") + "\n"
	if _, err := gitRun(gitDir, stdin, "bundle", "create", "--quiet", path, "--stdin"); err != nil {
		return "", fmt.Errorf("tasker: backing up the old refs: %w", err)
	}
	return path, nil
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
