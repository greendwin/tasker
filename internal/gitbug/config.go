// This file loads the git config the way git reads it from a working
// directory, so a linked worktree's own config is the one in effect.
package gitbug

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/git-bug/gitconfig"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// loadConfig reads the git config in effect in dir, which is any directory
// inside a worktree, or a git directory. It starts from the nearest directory
// at or above dir that is a worktree or a git directory, as
// repository.FindGitDir finds a repository: that is where git reads
// config.worktree and matches includeIf and safe.directory for a linked
// worktree.
//
// dir need not be absolute: loadConfig makes it absolute itself.
func loadConfig(dir string) (*gitconfig.Config, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("tasker: reading the git config of %s: %w", dir, err)
	}
	// repository.FindGitDir resolves symlinks before it walks up.
	if p, err := filepath.EvalSymlinks(abs); err == nil {
		abs = p
	}
	root, err := configRoot(abs)
	if err != nil {
		return nil, fmt.Errorf("tasker: reading the git config of %s: %w", dir, err)
	}
	env, err := gitconfig.Discover(root)
	if err != nil {
		return nil, fmt.Errorf("tasker: reading the git config of %s: %w", dir, err)
	}
	cfg, err := env.Load()
	if err != nil {
		return nil, fmt.Errorf("tasker: reading the git config of %s: %w", dir, err)
	}
	return cfg, nil
}

// configRoot walks up from abs and returns the first directory that holds a
// .git file or a .git folder that is a git directory, or is itself a git
// directory. A .git folder that is not a git directory is skipped, as git does.
func configRoot(abs string) (string, error) {
	for d := abs; ; d = filepath.Dir(d) {
		dot := filepath.Join(d, ".git")
		fi, err := os.Stat(dot)
		switch {
		case err == nil && fi.Mode().IsRegular():
			// A .git file (a linked worktree or a submodule): its gitdir:
			// line is not parsed here; gitconfig.Discover follows it.
			return d, nil
		case err == nil && fi.IsDir() && isGitDir(dot):
			return d, nil
		case err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR):
			return "", err
		}
		if isGitDir(d) {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("%w: %s, or any of its parents", repository.ErrNotARepo, abs)
		}
	}
}

// ErrNotARepo is wrapped by the error opening a board gives when no git
// repository holds the folder or any of its parents.
var ErrNotARepo = repository.ErrNotARepo

// isGitDir tells if dir holds a HEAD file and objects and refs folders.
func isGitDir(dir string) bool {
	if _, err := os.Lstat(filepath.Join(dir, "HEAD")); err != nil {
		return false
	}
	for _, name := range []string{"objects", "refs"} {
		if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || !fi.IsDir() {
			return false
		}
	}
	return true
}
