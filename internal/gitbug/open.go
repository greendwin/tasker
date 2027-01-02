// This file opens a repository's task storage, the board: one ref,
// refs/tasker/data, with its local storage in <gitdir>/tasker.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/git-bug/gitconfig"
	"github.com/greendwin/tasker/internal/gitbug/engine/cache"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	// oldNamespace is git-bug's own namespace, where git-bug keeps its
	// on-disk index inside the git directory. An import by move merges the
	// remotes' tickets through a git-bug cache there, as git-bug's pull would.
	oldNamespace = "git-bug"
	// boardNamespace is the board's local storage, <gitdir>/tasker.
	boardNamespace = "tasker"
)

var (
	ErrPartialClone = errors.New("tasker: this is a partial clone (cloned with --filter); tasker needs every object locally, so clone it again without --filter")
	ErrReftable     = errors.New("tasker: this repository stores refs as reftable, which tasker cannot read yet")
	ErrSHA256       = errors.New("tasker: this repository uses SHA-256 object names, which tasker cannot read yet")
	ErrNeedsNewer   = errors.New("tasker: this board needs a newer tasker")
)

// listUnimportedTickets is unimportedTickets; a variable so a test can make
// the listing fail.
var listUnimportedTickets = unimportedTickets

func open(dir string, source func(gitDir string) repository.ChangeSource) (*Repo, error) {
	o, err := openObjects(dir, boardNamespace)
	if err != nil {
		return nil, err
	}
	// The count only feeds a hint, so a repository whose refs cannot be
	// listed opens as one with nothing to hint at.
	unimported, err := listUnimportedTickets(context.Background(), o.objects, o.gitDir)
	if err != nil {
		unimported = 0
	}
	r, err := openBoardOn(o, openBoardRef(o.objects, o.gitDir, o.dir), source)
	if err != nil {
		return nil, err
	}
	r.unimported = unimported
	return r, nil
}

// repoObjects is a repository opened over its git objects, with its local
// storage in one cache namespace.
type repoObjects struct {
	repo     repository.Repo // closes the rest
	composed *repository.ComposedRepo
	objects  *repository.GoGitRepo
	gitDir   string // the common git directory
	dir      string // absolute; where the git config is read from
}

// openObjects is the start of every open: it finds the repository containing
// dir, refuses what tasker cannot read, and opens its git objects with the
// local storage <gitdir>/<cacheNamespace>. The caller closes o.repo.
func openObjects(dir, cacheNamespace string) (o repoObjects, err error) {
	// dir becomes the board's configDir: made absolute once, here, so a
	// later read of the config does not depend on the working directory.
	if o.dir, err = absDir(dir); err != nil {
		return repoObjects{}, err
	}
	// For a linked worktree, FindGitDir returns the common git directory, so
	// the board ref and the local storage are shared by every worktree.
	if o.gitDir, err = repository.FindGitDir(o.dir); err != nil {
		return repoObjects{}, fmt.Errorf("tasker: %w", err)
	}
	cfg, err := loadConfig(o.dir)
	if err != nil {
		return repoObjects{}, err
	}
	if err := checkRepoFormat(cfg); err != nil {
		return repoObjects{}, err
	}
	if o.repo, err = repository.OpenDefault(o.gitDir, cacheNamespace); err != nil {
		return repoObjects{}, fmt.Errorf("tasker: opening %s: %w", o.gitDir, err)
	}
	var ok bool
	if o.composed, ok = o.repo.(*repository.ComposedRepo); !ok {
		_ = o.repo.Close()
		return repoObjects{}, fmt.Errorf("tasker: opening %s: unexpected repository type %T", o.gitDir, o.repo)
	}
	if o.objects, ok = o.composed.RepoData.(*repository.GoGitRepo); !ok {
		_ = o.repo.Close()
		return repoObjects{}, fmt.Errorf("tasker: opening %s: unexpected repository data type %T", o.gitDir, o.composed.RepoData)
	}
	return o, nil
}

// unimportedTickets is, while refs/tasker/data does not exist, how many
// git-bug tickets the repository has under the local refs/bugs; 0 once the
// board exists, when git-bug's refs are git-bug's own business.
func unimportedTickets(ctx context.Context, objects *repository.GoGitRepo, gitDir string) (int, error) {
	board, err := optionalRef(ctx, objects, gitDir, boardRefNamespace, boardRefKey)
	if err != nil || board != "" {
		return 0, err
	}
	refs, err := objects.ListRefs(ctx, bugsNamespace)
	if err != nil {
		return 0, err
	}
	n := 0
	for key := range refs {
		if isOldRef("refs/" + bugsNamespace + "/" + key) {
			n++
		}
	}
	return n, nil
}

// openBoardOn is the end of opening a board, for open and for the tests'
// openBoard: it puts the board on ref over o's objects, refuses newer
// identities and loads the cache. It closes o.repo on failure.
func openBoardOn(o repoObjects, ref *boardRef, source func(gitDir string) repository.ChangeSource) (*Repo, error) {
	storage := newBoardStorage(o.objects, ref)
	o.composed.RepoData = storage
	authors, err := storage.ListRefs(context.Background(), "identities")
	if err != nil {
		_ = o.repo.Close()
		return nil, fmt.Errorf("tasker: listing the identities of %s: %w", o.gitDir, err)
	}
	if ids := storage.hidden("identities"); len(ids) > 0 {
		_ = o.repo.Close()
		return nil, fmt.Errorf("%w: identity %s uses a newer format", ErrNeedsNewer, ids[0][:7])
	}
	r, err := openCache(o.composed, o.gitDir, func(gitDir string) repository.ChangeSource {
		if inner := source(gitDir); inner != nil {
			return boardSource{inner: inner, storage: storage}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	r.board = storage
	r.snapshots = &snapshotCache{path: filepath.Join(o.gitDir, boardNamespace, snapshotsFile), authors: authorsKey(authors)}
	return r, nil
}

// openCache loads the git-bug cache over repo, closing repo on failure. It
// rebuilds the task clocks first if they are missing or corrupt, so git-bug's
// own rebuild, which fails on a damaged task, never runs.
func openCache(repo repository.Repo, gitDir string, source func(gitDir string) repository.ChangeSource) (*Repo, error) {
	if err := ensureClocks(context.Background(), repo); err != nil {
		_ = repo.Close()
		return nil, fmt.Errorf("tasker: rebuilding the task clocks of %s: %w", gitDir, err)
	}
	c, err := newCacheRetryingBusy(repo, source(gitDir))
	if err != nil {
		_ = repo.Close()
		return nil, fmt.Errorf("tasker: loading the task cache of %s: %w", gitDir, err)
	}
	return &Repo{cache: c, git: repo}, nil
}

// newCache is git-bug's cache open, a variable for a test to make it fail.
var newCache = cache.NewRepoCacheNoEvents

// busyRetries and busyDelay bound the retry of a cache open that fails with
// SQLITE_BUSY: up to busyRetries more attempts, waiting busyDelay, then twice
// that, and so on (about 3s in all). Variables for a test to shorten them.
var (
	busyRetries = 6
	busyDelay   = 50 * time.Millisecond
)

// newCacheRetryingBusy opens the cache, trying again when the open fails with
// SQLITE_BUSY: two processes building a fresh task index at once can lose the
// race in git-bug's index, though its own busy timeout should have covered it.
// A failed attempt leaves nothing to close but the index connection, which
// repo owns and the next attempt reuses; any other error is returned as is.
func newCacheRetryingBusy(repo repository.Repo, changes repository.ChangeSource) (*cache.RepoCache, error) {
	delay := busyDelay
	for attempt := 0; ; attempt++ {
		c, err := newCache(repo, changes)
		if err == nil || !isBusy(err) || attempt >= busyRetries {
			return c, err
		}
		time.Sleep(delay)
		delay *= 2
	}
}

// isBusy reports whether err is SQLite's "database is locked".
func isBusy(err error) bool {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		return sqliteErr.Code()&0xff == sqlite3.SQLITE_BUSY
	}
	// An error flattened to text on the way up.
	msg := err.Error()
	return strings.Contains(msg, "SQLITE_BUSY") || strings.Contains(msg, "database is locked")
}

// checkRepoFormat refuses what tasker cannot read.
func checkRepoFormat(cfg *gitconfig.Config) error {
	if _, ok := repoEntry(cfg, "extensions.partialClone"); ok {
		return ErrPartialClone
	}
	for _, remote := range cfg.Subsections("remote") {
		// A value that is not a boolean is not git's "true" either.
		if promisor, _ := cfg.Bool("remote."+remote+".promisor", false); promisor {
			return ErrPartialClone
		}
	}
	if strings.EqualFold(repoValue(cfg, "extensions.refStorage"), "reftable") {
		return ErrReftable
	}
	if strings.EqualFold(repoValue(cfg, "extensions.objectFormat"), "sha256") {
		return ErrSHA256
	}
	return nil
}

// repoValue is the last value of key in the repository's own config, "" if
// none: git reads a repository's format and extensions nowhere else.
func repoValue(cfg *gitconfig.Config, key string) string {
	e, _ := repoEntry(cfg, key)
	return e.Value
}

// repoEntry is the last entry of key in the repository's own config, and
// whether there is one: a valueless or empty entry is still present.
func repoEntry(cfg *gitconfig.Config, key string) (gitconfig.Entry, bool) {
	var found gitconfig.Entry
	ok := false
	for _, e := range cfg.GetAll(key) {
		if e.Origin.Scope == gitconfig.ScopeLocal || e.Origin.Scope == gitconfig.ScopeWorktree {
			found, ok = e, true
		}
	}
	return found, ok
}

// shownOldRefs is how many old refs an error lists (see shownRefs).
const shownOldRefs = 5

// oldRefHashes is, by full name with their commits, what the old storage has
// in this repository: the refs under refs/bugs and refs/identities, and under
// refs/remotes/<r>/bugs and refs/remotes/<r>/identities for any remote r,
// configured or not, so tracking refs a removed remote left behind count too.
func oldRefHashes(ctx context.Context, git repository.RepoData) (map[string]repository.Hash, error) {
	out := map[string]repository.Hash{}
	for _, prefix := range append(slices.Clone(oldNamespaces), "remotes") {
		refs, err := git.ListRefs(ctx, prefix)
		if err != nil {
			return nil, err
		}
		for key, h := range refs {
			if name := "refs/" + prefix + "/" + key; isOldRef(name) {
				out[name] = h
			}
		}
	}
	return out, nil
}

// parseOldRef sorts the full name of an old ref, refs/<ns>/<key> or
// refs/remotes/<r>/<ns>/<key>, into its remote ("" for a local ref), namespace
// and key. Like the glob refs/remotes/*/bugs/, r is one path segment. It
// accepts only an old namespace with a key that is an entity id, so a branch
// such as refs/remotes/origin/bugs/fix-login is not an old ref.
func parseOldRef(name string) (remote, ns, key string, ok bool) {
	rest, ok := strings.CutPrefix(name, "refs/")
	if !ok {
		return "", "", "", false
	}
	if tail, isRemote := strings.CutPrefix(rest, "remotes/"); isRemote {
		if remote, rest, ok = strings.Cut(tail, "/"); !ok || remote == "" {
			return "", "", "", false
		}
	}
	ns, key, ok = strings.Cut(rest, "/")
	if !ok || !slices.Contains(oldNamespaces, ns) || entity.Id(key).Validate() != nil {
		return "", "", "", false
	}
	return remote, ns, key, true
}

// isOldRef reports whether the full ref name is an old ref (see parseOldRef).
func isOldRef(name string) bool {
	_, _, _, ok := parseOldRef(name)
	return ok
}

// shownRefs lists the first shownOldRefs of refs, one per line, then how
// many more there are.
func shownRefs(refs []string) string {
	var b strings.Builder
	for _, ref := range refs[:min(len(refs), shownOldRefs)] {
		b.WriteString("  " + ref + "\n")
	}
	if len(refs) > shownOldRefs {
		fmt.Fprintf(&b, "  and %d more\n", len(refs)-shownOldRefs)
	}
	return b.String()
}

// absDir is dir made absolute, for use as a board's configDir.
func absDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("tasker: %w", err)
	}
	return abs, nil
}
