// This file loads the git config the way git reads it from a working
// directory, so a linked worktree's own config is the one in effect.
package gitbug

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/gitconfig"
)

// loadConfig reads the git config in effect in dir, which is any directory
// inside a worktree, or a git directory. It starts from the nearest directory
// at or above dir that holds a .git entry, file or folder: that is where git
// reads config.worktree and matches includeIf and safe.directory for a linked
// worktree. With none, dir is looked up as a git directory.
func loadConfig(dir string) (*gitconfig.Config, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("tasker: reading the git config of %s: %w", dir, err)
	}
	root := ""
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			root = d
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	if root == "" {
		if root, err = repository.FindGitDir(abs); err != nil {
			return nil, fmt.Errorf("tasker: reading the git config of %s: %w", dir, err)
		}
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
