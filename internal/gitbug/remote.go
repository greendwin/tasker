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

// remotesWithURL is the remotes of the config that have a url, sorted. A
// section without one, as a global remote.origin.tagopt makes, is no remote
// to sync with.
func remotesWithURL(cfg *gitconfig.Config) []string {
	var out []string
	for _, name := range cfg.Subsections("remote") {
		if len(cfg.GetAll("remote."+name+".url")) > 0 {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// chooseRemote names the remote to sync with: flag, else git config
// tasker.sync.remote, else origin if it exists, else the only remote.
func chooseRemote(cfg *gitconfig.Config, flag string) (string, error) {
	// What the user names may be any remote section; what is chosen for
	// them must have a url.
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
	real := remotesWithURL(cfg)
	if len(real) == 0 {
		return "", ErrNoRemote
	}
	if slices.Contains(real, "origin") {
		return "origin", nil
	}
	if len(real) == 1 {
		return real[0], nil
	}
	return "", &manyRemotesError{remotes: strings.Join(real, ", ")}
}

// manyRemotesError is several remotes, none of them the one to use.
type manyRemotesError struct{ remotes string }

func (e *manyRemotesError) Error() string {
	return "tasker: choose a remote with --remote or git config tasker.sync.remote: " + e.remotes
}
