//go:build !windows

package gitbug

import (
	"context"

	"github.com/git-bug/git-bug/repository"
)

// renameRefused is false: only Windows refuses a rename over an open file.
func renameRefused(error) bool { return false }

// dropOwnLock has nothing to do: elsewhere UpdateRef can always remove its lock.
func dropOwnLock(string, repository.Hash) error { return nil }

// lockSharedMoves has nothing to do, as there is no lock to drop.
func lockSharedMoves(context.Context, string) (release func(), alone bool) { return func() {}, true }
