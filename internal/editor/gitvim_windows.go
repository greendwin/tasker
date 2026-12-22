//go:build windows

package editor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// gitVim is the vim.exe Git for Windows ships, found from git's exec path
// (run in dir), when that file exists. Git starts its default vi through its
// own sh; tasker starts editors without a shell, so it runs vim.exe directly.
func gitVim(dir string) (string, bool) {
	cmd := exec.Command("git", "--exec-path")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	vim := vimBesideExecPath(filepath.FromSlash(strings.TrimSpace(string(out))))
	if fi, err := os.Stat(vim); err != nil || fi.IsDir() {
		return "", false
	}
	return vim, true
}

// vimBesideExecPath is where Git for Windows keeps vim.exe, given its exec
// path (<git>\mingw64\libexec\git-core): <git>\usr\bin\vim.exe.
func vimBesideExecPath(execPath string) string {
	return filepath.Join(execPath, "..", "..", "..", "usr", "bin", "vim.exe")
}
