// This file picks the remote that tasker sync talks to.
package gitbug

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/git-bug/gitconfig"
)

// ErrNoRemote is returned when the repository has no remote at all.
var ErrNoRemote = errors.New("tasker: this repository has no remote to sync with; add one with git remote add")

// chooseRemote names the remote to sync with: flag, else git config
// tasker.sync.remote, else origin if it exists, else the only remote.
func chooseRemote(cfg *gitconfig.Config, flag string) (string, error) {
	remotes := slices.Clone(cfg.Subsections("remote"))
	slices.Sort(remotes)
	if len(remotes) == 0 {
		return "", ErrNoRemote
	}
	list := strings.Join(remotes, ", ")
	if flag != "" {
		if !slices.Contains(remotes, flag) {
			return "", fmt.Errorf("tasker: no remote named %q; remotes: %s", flag, list)
		}
		return flag, nil
	}
	if all := cfg.GetAll("tasker.sync.remote"); len(all) > 0 {
		name := all[len(all)-1].Value
		if !slices.Contains(remotes, name) {
			return "", fmt.Errorf("tasker: tasker.sync.remote names no remote: %q; remotes: %s", name, list)
		}
		return name, nil
	}
	if slices.Contains(remotes, "origin") {
		return "origin", nil
	}
	if len(remotes) == 1 {
		return remotes[0], nil
	}
	return "", fmt.Errorf("tasker: choose a remote with --remote or git config tasker.sync.remote: %s", list)
}
