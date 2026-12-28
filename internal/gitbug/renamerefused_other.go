//go:build !windows

package gitbug

import "github.com/git-bug/git-bug/repository"

// renameRefused is false: only Windows refuses a rename over an open file.
func renameRefused(error) bool { return false }

// dropOwnLock has nothing to do: elsewhere UpdateRef can always remove its lock.
func dropOwnLock(string, repository.Hash) error { return nil }
