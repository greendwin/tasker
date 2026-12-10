// This file opens a repository's task storage: git-bug's refs (refs/bugs,
// refs/identities) by default, or the board, one ref refs/tasker/data, when
// git config tasker.storage is board.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/gitconfig"
)

const (
	// oldNamespace is where git-bug keeps its on-disk index inside the git
	// directory. The old storage uses git-bug's own namespace, which is what
	// lets the git-bug CLI and tasker share its data.
	oldNamespace = "git-bug"
	// boardNamespace is the board storage's local storage, <gitdir>/tasker.
	boardNamespace = "tasker"
)

var (
	ErrPartialClone   = errors.New("tasker: this is a partial clone (cloned with --filter); tasker needs every object locally, so clone it again without --filter")
	ErrReftable       = errors.New("tasker: this repository stores refs as reftable, which tasker cannot read yet")
	ErrSHA256         = errors.New("tasker: this repository uses SHA-256 object names, which tasker cannot read yet")
	ErrUnknownStorage = errors.New("tasker: unknown tasker.storage value")
	ErrNeedsNewer     = errors.New("tasker: this board needs a newer tasker")
	ErrOldRefsOnBoard = errors.New("tasker: tasker.storage=board is set, but this repository has tasks in the old storage")
)

func open(dir string, source func(gitDir string) repository.ChangeSource) (*Repo, error) {
	// dir becomes the board's configDir: made absolute once, here, so a
	// later read of the config does not depend on the working directory.
	dir, err := absDir(dir)
	if err != nil {
		return nil, err
	}
	// For a linked worktree, FindGitDir returns the common git directory, so
	// the board ref and the local storage are shared by every worktree.
	gitDir, err := repository.FindGitDir(dir)
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}

	cfg, err := loadConfig(dir)
	if err != nil {
		return nil, err
	}
	if err := checkRepoFormat(cfg); err != nil {
		return nil, err
	}

	board, setIn, err := usesBoard(cfg)
	if err != nil {
		return nil, err
	}
	if !board {
		repo, err := repository.OpenDefault(gitDir, oldNamespace)
		if err != nil {
			return nil, fmt.Errorf("tasker: opening %s: %w", gitDir, err)
		}
		return openCache(repo, gitDir, source)
	}

	repo, err := repository.OpenDefault(gitDir, boardNamespace)
	if err != nil {
		return nil, fmt.Errorf("tasker: opening %s: %w", gitDir, err)
	}
	composed, ok := repo.(*repository.ComposedRepo)
	if !ok {
		_ = repo.Close()
		return nil, fmt.Errorf("tasker: opening %s: unexpected repository type %T", gitDir, repo)
	}
	objects, err := boardObjects(repo, composed, gitDir)
	if err != nil {
		return nil, err
	}

	old, err := oldRefs(context.Background(), objects)
	if err != nil {
		_ = repo.Close()
		return nil, fmt.Errorf("tasker: looking for old refs in %s: %w", gitDir, err)
	}
	if len(old) > 0 {
		data, staging, parent, err := boardAndStaging(objects)
		_ = repo.Close()
		if err != nil {
			return nil, err
		}
		return nil, oldRefsError(old, setIn, gitDir, data, resumable(data, staging, parent))
	}

	return openBoardOn(repo, composed, objects, openBoardRef(objects, gitDir, dir), gitDir, source)
}

// boardObjects is the git object store under a board's repository, closing
// repo when there is none.
func boardObjects(repo repository.Repo, composed *repository.ComposedRepo, gitDir string) (*repository.GoGitRepo, error) {
	objects, ok := composed.RepoData.(*repository.GoGitRepo)
	if !ok {
		_ = repo.Close()
		return nil, fmt.Errorf("tasker: opening %s: unexpected repository data type %T", gitDir, composed.RepoData)
	}
	return objects, nil
}

// openBoard opens the board whose ref ref returns, with its local storage in
// <gitdir>/<cacheNamespace>. Unlike open it does not read tasker.storage or
// look for old refs, and it watches no changes: it is for a board that is not
// the repository's own yet, such as the one an upgrade stages. Like open, it
// refuses a board holding an identity in a newer format.
func openBoard(dir string, ref func(git *repository.GoGitRepo, gitDir, configDir string) *boardRef, cacheNamespace string) (*Repo, error) {
	dir, err := absDir(dir)
	if err != nil {
		return nil, err
	}
	gitDir, err := repository.FindGitDir(dir)
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return nil, err
	}
	if err := checkRepoFormat(cfg); err != nil {
		return nil, err
	}
	repo, err := repository.OpenDefault(gitDir, cacheNamespace)
	if err != nil {
		return nil, fmt.Errorf("tasker: opening %s: %w", gitDir, err)
	}
	composed, ok := repo.(*repository.ComposedRepo)
	if !ok {
		_ = repo.Close()
		return nil, fmt.Errorf("tasker: opening %s: unexpected repository type %T", gitDir, repo)
	}
	objects, err := boardObjects(repo, composed, gitDir)
	if err != nil {
		return nil, err
	}
	return openBoardOn(repo, composed, objects, ref(objects, gitDir, dir), gitDir, func(string) repository.ChangeSource { return nil })
}

// openBoardOn is the end of both ways to open a board: it puts the board over
// objects, refuses newer identities and loads the cache.
func openBoardOn(repo repository.Repo, composed *repository.ComposedRepo, objects *repository.GoGitRepo, ref *boardRef, gitDir string, source func(gitDir string) repository.ChangeSource) (*Repo, error) {
	storage := newBoardStorage(objects, ref)
	composed.RepoData = storage
	if _, err := storage.ListRefs(context.Background(), "identities"); err != nil {
		_ = repo.Close()
		return nil, fmt.Errorf("tasker: listing the identities of %s: %w", gitDir, err)
	}
	if ids := storage.hidden("identities"); len(ids) > 0 {
		_ = repo.Close()
		return nil, fmt.Errorf("%w: identity %s uses a newer format", ErrNeedsNewer, ids[0][:7])
	}
	r, err := openCache(composed, gitDir, func(gitDir string) repository.ChangeSource {
		if inner := source(gitDir); inner != nil {
			return boardSource{inner: withBackstop(inner), storage: storage}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	r.board = storage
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
	c, err := cache.NewRepoCacheNoEvents(repo, source(gitDir))
	if err != nil {
		_ = repo.Close()
		return nil, fmt.Errorf("tasker: loading the task cache of %s: %w", gitDir, err)
	}
	return &Repo{cache: c, git: repo}, nil
}

// checkRepoFormat refuses what neither storage can read.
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

// shownOldRefs is how many old refs the ErrOldRefsOnBoard message lists.
const shownOldRefs = 5

// usesBoard reports whether the repository opted into the board storage:
// tasker.storage unset means the old storage, "board" the board, and any other
// value, a mistyped one included, is refused. setIn names where the setting
// came from: its config file, or, for a setting with no file, "git -c or
// GIT_CONFIG_* environment variables".
func usesBoard(cfg *gitconfig.Config) (board bool, setIn string, err error) {
	e, ok := cfg.Get("tasker.storage")
	if !ok {
		return false, "", nil
	}
	file := e.Origin.File
	if file == "" {
		file = "git -c or GIT_CONFIG_* environment variables"
	}
	if e.Value == "board" && !e.Implicit {
		return true, file, nil
	}
	if e.Implicit {
		return false, "", fmt.Errorf("%w: the key has no value in %s; use \"board\" or unset it", ErrUnknownStorage, file)
	}
	return false, "", fmt.Errorf("%w %q in %s; use \"board\" or unset it", ErrUnknownStorage, e.Value, file)
}

// oldRefs lists, sorted by full name, what the old storage has in this
// repository: the refs under refs/bugs and refs/identities, and under
// refs/remotes/<r>/bugs and refs/remotes/<r>/identities for any remote r,
// configured or not, so tracking refs a removed remote left behind count too.
func oldRefs(ctx context.Context, git *repository.GoGitRepo) ([]string, error) {
	refs, err := oldRefHashes(ctx, git)
	if err != nil {
		return nil, err
	}
	return sortedKeys(refs), nil
}

// oldRefHashes is the refs oldRefs lists, by full name, with their commits.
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

// boardAndStaging is the commits of refs/tasker/data and refs/tasker/upgrade,
// "" for an absent ref, and the staging commit's first parent.
func boardAndStaging(objects *repository.GoGitRepo) (data, staging, parent repository.Hash, err error) {
	ctx := context.Background()
	if data, err = optionalRef(ctx, objects, boardRefNamespace, boardRefKey); err != nil {
		return "", "", "", err
	}
	if staging, err = optionalRef(ctx, objects, boardRefNamespace, stagingRefKey); err != nil {
		return "", "", "", err
	}
	if parent, err = firstParent(ctx, objects, staging); err != nil {
		return "", "", "", err
	}
	return data, staging, parent, nil
}

// oldRefsError is ErrOldRefsOnBoard with the old refs found and the way out,
// which depends on the board ref data ("" for absent) and on resume, whether
// an interrupted upgrade can resume: with no board, tasker upgrade moves them
// onto it (or unsetting tasker.storage in setIn keeps the old storage); with
// an upgrade to resume, tasker upgrade finishes it; with a board alone, they
// are leftovers to delete.
func oldRefsError(refs []string, setIn, gitDir string, data repository.Hash, resume bool) error {
	var way string
	switch {
	case data == "":
		way = "To keep using the old storage instead, unset tasker.storage in " + setIn + ".\n" +
			"Run tasker upgrade to move them onto the board."
	case resume:
		way = "Run tasker upgrade to finish the upgrade."
	default:
		way = "The board already exists. " + leftoversHint(gitDir)
	}
	return fmt.Errorf("%w:\n%s%s", ErrOldRefsOnBoard, shownRefs(refs), way)
}

// absDir is dir made absolute, for use as a board's configDir.
func absDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("tasker: %w", err)
	}
	return abs, nil
}
