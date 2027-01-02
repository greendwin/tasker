//go:build !windows

package gitbug

import (
	"context"
	"os"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// renameRefused is false: only Windows refuses a rename over an open file.
func renameRefused(error) bool { return false }

// lockRefused is false: elsewhere a removed file is gone at once.
func lockRefused(error) bool { return false }

// beingDeleted is false: elsewhere a removed file is gone at once.
func beingDeleted(error) bool { return false }

// dropOwnLock has nothing to do: elsewhere UpdateRef can always remove its lock.
func dropOwnLock(string, repository.Hash) error { return nil }

// readShared reads the file at path; elsewhere reading keeps nobody from
// renaming or removing it.
func readShared(path string) (string, error) {
	data, err := os.ReadFile(path)
	return string(data), err
}

// lockSharedMoves has nothing to do, as there is no lock to drop.
func lockSharedMoves(context.Context, string) (release func(), alone bool) { return func() {}, true }
