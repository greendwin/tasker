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

const bashCompletion = "/usr/share/bash-completion/bash_completion"

// Category names with spaces reach bash's command line escaped, also when
// several match: bash then inserts the start they share.
func TestBashScript(t *testing.T) {
	if _, err := os.Stat(bashCompletion); err != nil {
		t.Skip("no bash-completion")
	}
	taskerOnPath(t, "bash")
	dir := testrepo.New(t)
	seedCategories(t, dir, "feature complete", "feature x", "bugs")
	mustRun(t, dir, "new", "Story A")

	for _, tc := range []struct{ words, flags, typed, want string }{
		{"new --cat", "", "bu", "bugs\n"},
		{"new --cat", "", "fe", "feature\\ complete\nfeature\\ x\n"},
		{"add", "", "fe", "feature\\ complete\nfeature\\ x\n"}, // beside tasks
		{"new --cat", "", `feature\ `, "feature\\ complete\nfeature\\ x\n"},
		{"new --cat", "", `feature\ c`, "feature\\ complete\n"},
		{"new --cat", "--no-descriptions", "fe", "feature\\ complete\nfeature\\ x\n"},
	} {
		cmd := exec.Command("bash", "--norc", "-c", `
source `+bashCompletion+`
source <(tasker completion bash `+tc.flags+`)
COMP_WORDS=(tasker `+tc.words+` "$1") COMP_CWORD=$((${#COMP_WORDS[@]}-1)) COMP_TYPE=9
COMP_LINE="${COMP_WORDS[*]}"
COMP_POINT=${#COMP_LINE}
__start_tasker 2>/dev/null
printf '%s\n' "${COMPREPLY[@]}"`, "bash", tc.typed)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash: %v\n%s", err, out)
		}
		if got := string(out); got != tc.want {
			t.Errorf("%s %s: bash completes %q to %q, want %q", tc.words, tc.flags, tc.typed, got, tc.want)
		}
	}
}

// The installed block works in a bash that has not loaded bash-completion.
func TestBashBlock(t *testing.T) {
	if _, err := os.Stat(bashCompletion); err != nil {
		t.Skip("no bash-completion")
	}
	taskerOnPath(t, "bash")
	home := t.TempDir()
	t.Setenv("HOME", home)
	if out, err := exec.Command("tasker", "completion", "bash", "--install").CombinedOutput(); err != nil {
		t.Fatalf("--install: %v\n%s", err, out)
	}
	script := "source ~/.bashrc; declare -F _get_comp_words_by_ref __start_tasker"
	out, err := exec.Command("bash", "--norc", "-c", script).CombinedOutput()
	if got, want := string(out), "_get_comp_words_by_ref\n__start_tasker\n"; err != nil || got != want {
		t.Errorf("bash has %q (%v), want %q", got, err, want)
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

// mcp-tasker's completion files evaluate what tasker prints when
// _TASKER_COMPLETE is set, so it prints nothing: help would be run as code.
func TestOldCompletionCallPrintsNothing(t *testing.T) {
	taskerOnPath(t, "sh")
	cmd := exec.Command("tasker")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "_TASKER_COMPLETE=complete_zsh", "_TYPER_COMPLETE_ARGS=tasker ")
	if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("tasker printed %q (%v), want nothing", out, err)
	}
}
