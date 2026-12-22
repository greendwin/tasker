//go:build windows

package editor

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestVimBesideExecPath(t *testing.T) {
	got := vimBesideExecPath(`C:\Program Files\Git\mingw64\libexec\git-core`)
	if want := `C:\Program Files\Git\usr\bin\vim.exe`; got != want {
		t.Fatalf("vimBesideExecPath = %q, want %q", got, want)
	}
}

// Git's default vi, with only git.exe's folder on PATH, becomes the vim.exe
// Git for Windows ships: its vi is a sh script Windows cannot start.
func TestCommandFallsBackToGitsVim(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not on PATH")
	}
	out, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	vim := vimBesideExecPath(filepath.FromSlash(strings.TrimSpace(string(out))))
	if _, err := os.Stat(vim); err != nil {
		t.Skipf("no Git for Windows vim at %s", vim)
	}
	dir := commandEnv(t, "vi")
	t.Setenv("PATH", filepath.Dir(git))

	got, err := Command(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{vim}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Command = %q, want %q", got, want)
	}
}
