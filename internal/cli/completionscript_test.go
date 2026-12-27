package cli_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// taskerOnPath builds tasker into a folder it puts first on PATH, for a test
// that runs a real shell. It skips where shell is missing.
func taskerOnPath(t *testing.T, shell string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a Windows build does not see the shell's paths")
	}
	if _, err := exec.LookPath(shell); err != nil {
		t.Skipf("no %s", shell)
	}
	bin := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "tasker"), "../../cmd/tasker")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A category name with a space reaches bash's command line as one word.
func TestBashScript(t *testing.T) {
	const lib = "/usr/share/bash-completion/bash_completion"
	if _, err := os.Stat(lib); err != nil {
		t.Skip("no bash-completion")
	}
	taskerOnPath(t, "bash")
	dir := testrepo.New(t)
	seedCategories(t, dir, "feature complete", "bugs")

	cmd := exec.Command("bash", "--norc", "-c", `
source `+lib+`
source <(tasker completion bash)
COMP_WORDS=(tasker new --cat fe) COMP_CWORD=3 COMP_TYPE=9
COMP_LINE="${COMP_WORDS[*]}"
COMP_POINT=${#COMP_LINE}
__start_tasker 2>/dev/null
printf '%s\n' "${COMPREPLY[@]}"`)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	if got, want := string(out), "feature\\ complete\n"; got != want {
		t.Errorf("bash completes to %q, want %q", got, want)
	}
}

// The installed block works in a zsh that has not set completion up.
func TestZshBlock(t *testing.T) {
	taskerOnPath(t, "zsh")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", home)
	if out, err := exec.Command("tasker", "completion", "zsh", "--install").CombinedOutput(); err != nil {
		t.Fatalf("--install: %v\n%s", err, out)
	}
	out, err := exec.Command("zsh", "-d", "-i", "-c", "echo ${_comps[tasker]}").Output()
	if err != nil {
		t.Fatalf("zsh: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "_tasker" {
		t.Errorf("zsh completes tasker with %q, want _tasker", got)
	}
}
