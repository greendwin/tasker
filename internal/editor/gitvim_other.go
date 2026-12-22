//go:build !windows

package editor

// gitVim finds nothing: outside Windows git's vi is a program of its own.
func gitVim(string) (string, bool) { return "", false }
