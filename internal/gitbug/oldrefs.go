// This file handles git-bug's own refs for an import (see import.go): it
// merges the remotes' tracking refs into the local ones, bundles the refs up
// as a backup, finds the refs in git-bug's outdated id format, and runs the
// git commands that list and delete refs.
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

	gbidentity "github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// ErrOldStorageChanged is a move that found git-bug's refs changed between
// the import and their deletion, and so deleted none of them.
var ErrOldStorageChanged = errors.New("tasker: git-bug's refs changed during the move, so none was deleted; close other git-bug sessions and run tasker upgrade again")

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

const (
	// stagingRefKey names refs/tasker/upgrade, where tasker 0.5's upgrade
	// staged its board; Import deletes one it finds.
	stagingRefKey = "upgrade"
	// stagingRefName is refs/tasker/upgrade.
	stagingRefName = "refs/" + boardRefNamespace + "/" + stagingRefKey
)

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

// merge merges each remote's git-bug tracking refs into the local git-bug refs,
// as a git-bug pull would, through old, git-bug's cache over filter, except
// for the entities whose local copy cannot be read: those are imported as they
// are. Any other entity that fails to merge fails the import, naming them all
// and the remotes merged without a failure; the merges that succeeded stay in
// refs/bugs, as with git bug pull.
func merge(ctx context.Context, old *Repo, filter *mergeFilter, gitDir string) error {
	filter.skip = map[string]map[string]bool{bugsNamespace: {}, "identities": {}}
	resolve := map[string]func(entity.Id) error{
		bugsNamespace: func(id entity.Id) error { _, err := old.cache.Bugs().Resolve(ctx, id); return err },
		"identities":  func(id entity.Id) error { _, err := old.cache.Identities().Resolve(ctx, id); return err },
	}
	for _, ns := range oldNamespaces {
		refs, err := filter.RepoData.ListRefs(ctx, ns)
		if err != nil {
			return fmt.Errorf("tasker: listing git-bug's %s refs: %w", ns, err)
		}
		for key := range refs {
			if resolve[ns](entity.Id(key)) != nil {
				filter.skip[ns][key] = true
			}
		}
	}
	remotes, err := oldTracking(ctx, old)
	if err != nil {
		return err
	}
	if len(remotes) > 0 {
		if err := checkUserIdentity(ctx, old, gitDir); err != nil {
			return err
		}
	}
	var failed, merged []string
	for _, r := range sortedKeys(remotes) {
		before := len(failed)
		for res := range old.cache.MergeAll(ctx, r) {
			switch {
			case res.Err != nil:
				failed = append(failed, mergeFailure(r, remotes[r], res.Id, res.Err.Error()))
			case res.Status == entity.MergeStatusInvalid || res.Status == entity.MergeStatusError:
				failed = append(failed, mergeFailure(r, remotes[r], res.Id, res.Reason))
			}
		}
		if len(failed) == before {
			merged = append(merged, r)
		}
	}
	if len(failed) > 0 {
		names := "none"
		if len(merged) > 0 {
			names = strings.Join(merged, ", ")
		}
		return fmt.Errorf("tasker: merging git-bug's tracking refs failed:\n  %s\n"+
			"already merged from: %s\n"+
			"To import without them, delete those tracking refs with git update-ref -d <ref> "+
			"and run tasker upgrade again; the next fetch brings them back.",
			strings.Join(failed, "\n  "), names)
	}
	return nil
}

// checkUserIdentity fails, naming the identity and the ways out, when
// git-bug.identity is set but git-bug's cache cannot read it: git-bug's merge
// needs it, and would stop without saying which identity or what to do.
func checkUserIdentity(ctx context.Context, old *Repo, gitDir string) error {
	_, err := old.cache.GetUserIdentity(ctx)
	if err == nil || errors.Is(err, gbidentity.ErrNoIdentitySet) {
		return nil
	}
	// A failed config read yields no ids; the message then says so.
	ids, _ := gitRun(gitDir, "", "config", "--get-all", "git-bug.identity")
	return userIdentityError(strings.Fields(ids), err)
}

// userIdentityError is checkUserIdentity's error for err, naming ids, the
// values of git-bug.identity: several set reads differently from one git-bug's
// cache cannot read.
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
	if len(ids) == 0 {
		return fmt.Errorf("tasker: reading git config failed: %w; "+
			"check git-bug.identity with git config --get-all git-bug.identity", err)
	}
	named := " " + strings.Join(ids, ", ")
	return fmt.Errorf("tasker: cannot read your git-bug identity%s (git-bug.identity), "+
		"which merging the remotes' tasks needs: %w\n"+
		"Repair it, or run git config --unset git-bug.identity and tasker upgrade again.",
		named, err)
}

// mergeFailure names the tracking ref of remote whose entity id failed to
// merge, found in heads, the remote's git-bug heads: "<ref>: <reason>". With no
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

// optionalRef is the commit refs/<ns>/<key> points at, "" when it is absent.
func optionalRef(ctx context.Context, git *repository.GoGitRepo, gitDir, ns, key string) (repository.Hash, error) {
	h, err := resolveRef(ctx, git, gitDir, ns, key)
	if errors.Is(err, repository.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("tasker: reading refs/%s/%s: %w", ns, key, err)
	}
	return h, nil
}

// staleBackupAge is how old a backup-*.tmp or backup-*.tmp.lock must be for
// a backup to remove it, and a temporary file of the kept snapshots for a save
// to: a younger one may be another run's, still writing.
const staleBackupAge = 24 * time.Hour

// bundleHook runs after git has bundled the backup to tmpPath, before the
// rename. An error stops the backup there. Tests only.
var bundleHook = func(tmpPath string) error { return nil }

// backupOldRefs bundles refs into <gitdir>/tasker/backup-<UTC time>.bundle
// and returns its path. It never replaces a file: when that name is taken it
// adds -2, -3, …. The bundle is written under a temporary name in the same
// folder (so on the same volume) and renamed once git has finished and closed
// it, so an interrupted run leaves no backup-*.bundle that is not whole. A
// failed run removes its own temporary, and the lock git bundle may leave
// beside it; the backup-*.tmp and backup-*.tmp.lock files an interrupted run
// left are removed first, once older than staleBackupAge, since a younger one
// may be another run's backup in progress.
func backupOldRefs(gitDir string, refs []string) (path string, err error) {
	folder := filepath.Join(gitDir, boardNamespace)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", fmt.Errorf("tasker: creating %s: %w", folder, err)
	}
	if err := removeTemporaries(folder, time.Now().Add(-staleBackupAge), backupTemporaries...); err != nil {
		return "", err
	}
	stamp := time.Now().UTC().Format("20060102-150405")
	tmp, err := os.CreateTemp(folder, "backup-"+stamp+"-*.tmp")
	if err != nil {
		return "", fmt.Errorf("tasker: creating the backup in %s: %w", folder, err)
	}
	tmpPath := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmpPath)
			_ = os.Remove(tmpPath + ".lock")
		}
	}()
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("tasker: creating the backup %s: %w", tmpPath, err)
	}
	stdin := strings.Join(refs, "\n") + "\n"
	if _, err := gitRun(gitDir, stdin, "bundle", "create", "--quiet", tmpPath, "--stdin"); err != nil {
		return "", fmt.Errorf("tasker: backing up git-bug's refs: %w", err)
	}
	if err := bundleHook(tmpPath); err != nil {
		return "", err
	}
	// The final name is claimed with O_EXCL, so no file is replaced; the
	// rename then moves the bundle over the empty file just claimed.
	if path, err = reserveBackup(folder, stamp); err != nil {
		return "", err
	}
	if err := renameWaiting(tmpPath, path); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("tasker: renaming the backup to %s: %w", path, err)
	}
	return path, nil
}

// renameWaiting is os.Rename that tries again for up to renameRetryWindow
// while Windows refuses it, as it does while another program has either file
// open, such as a virus scanner the one just written.
func renameWaiting(from, to string) error {
	for giveUp := time.Now().Add(renameRetryWindow); ; time.Sleep(renameRetryPause) {
		if err := os.Rename(from, to); err == nil || !renameRefused(err) || time.Now().After(giveUp) {
			return err
		}
	}
}

// backupTemporaries are the names of the files an unfinished backup leaves.
var backupTemporaries = []string{"backup-*.tmp", "backup-*.tmp.lock"}

// removeTemporaries removes from folder the files last changed before cutoff
// whose name matches one of patterns. A missing folder holds none.
func removeTemporaries(folder string, cutoff time.Time, patterns ...string) error {
	// Matched by name, not globbed over the whole path: the git dir may hold
	// [, * or ?, which Glob would read as pattern characters.
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("tasker: listing %s: %w", folder, err)
	}
	for _, e := range entries {
		if !slices.ContainsFunc(patterns, func(p string) bool { ok, _ := filepath.Match(p, e.Name()); return ok }) {
			continue
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue // its run removed it meanwhile
		}
		if err != nil {
			return fmt.Errorf("tasker: reading %s: %w", filepath.Join(folder, e.Name()), err)
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}
		f := filepath.Join(folder, e.Name())
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("tasker: removing the unfinished %s: %w", f, err)
		}
	}
	return nil
}

// backupsIn is the backup-*.bundle files in folder, sorted, except skip.
func backupsIn(folder, skip string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, fmt.Errorf("tasker: listing %s: %w", folder, err)
	}
	var found []string
	for _, e := range entries {
		if ok, _ := filepath.Match("backup-*.bundle", e.Name()); !ok || e.IsDir() {
			continue
		}
		// An empty one is a name reserved by a run stopped before its
		// bundle was written over it: no backup.
		if info, err := e.Info(); err != nil || info.Size() == 0 {
			continue
		}
		if f := filepath.Join(folder, e.Name()); f != skip {
			found = append(found, f)
		}
	}
	return found, nil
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
		return nil, fmt.Errorf("tasker: listing git-bug's refs: %w", err)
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

// updateRefs runs the update-ref commands of cmds as one transaction: every
// one of them happens, or none does.
func updateRefs(gitDir, cmds string) error {
	_, err := gitRun(gitDir, "start\n"+cmds+"prepare\ncommit\n", "update-ref", "--stdin")
	return err
}

// gitRun runs git on gitDir with stdin, out of reach of the terminal's Ctrl+C
// (see ownGroup), returning its standard output.
func gitRun(gitDir, stdin string, args ...string) (string, error) {
	out, _, err := gitRunLoud(gitDir, stdin, args...)
	return out, err
}

// gitRunLoud is gitRun that returns git's standard error too: some commands
// succeed and complain.
func gitRunLoud(gitDir, stdin string, args ...string) (out, complaint string, err error) {
	cmd := exec.Command("git", append([]string{"--git-dir=" + gitDir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	ownGroup(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), stderr.String(), fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), stderr.String(), nil
}
