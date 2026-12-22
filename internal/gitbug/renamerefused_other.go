//go:build !windows

package gitbug

// renameRefused is false: only Windows refuses a rename over an open file.
func renameRefused(error) bool { return false }
