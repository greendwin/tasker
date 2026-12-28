package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const zshBlock = `# >>> tasker completion >>>
if command -v tasker >/dev/null; then
  (( $+functions[compdef] )) || { autoload -Uz compinit && compinit; }
  source <(tasker completion zsh)
fi
# <<< tasker completion <<<
`

// bashBlock is the block for a bash whose bash-completion is the file lib.
func bashBlock(lib string) string {
	return `# >>> tasker completion >>>
if command -v tasker >/dev/null; then
  if ! declare -F _get_comp_words_by_ref >/dev/null && [[ -r '` + lib + `' ]]; then source '` + lib + `'; fi
  if declare -F _get_comp_words_by_ref >/dev/null; then source <(tasker completion bash); fi
fi
# <<< tasker completion <<<
`
}

// shellHome is an empty home folder for one test, with this tasker on PATH
// and bash-completion installed.
func shellHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	self := tempFile(t, "tasker")
	stubTasker(t, self, nil, self)
	stubBashCompletion(t, tempFile(t, "bash_completion"))
	return home
}

func stubBashCompletion(t *testing.T, files ...string) {
	t.Helper()
	old := bashCompletionFiles
	t.Cleanup(func() { bashCompletionFiles = old })
	bashCompletionFiles = files
}

func runCompletion(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	e, out := testEnv(t.TempDir(), nil)
	code := runEnv(e, append([]string{"completion"}, args...), nil)
	return out.String(), e.stderr.(*bytes.Buffer).String(), code
}

// install runs the installer for shell and requires that it succeeds
// without a warning; it returns what it printed.
func install(t *testing.T, shell string) string {
	t.Helper()
	out, errOut, code := runCompletion(t, shell, "--install")
	if code != 0 || errOut != "" {
		t.Fatalf("%s --install: exit %d, stderr %q", shell, code, errOut)
	}
	return out
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallNewFile(t *testing.T) {
	for _, tc := range []struct{ shell, file, block string }{
		{"zsh", ".zshrc", zshBlock},
		{"bash", ".bashrc", ""},
	} {
		path := filepath.Join(shellHome(t), tc.file)
		out := install(t, tc.shell)
		if want := "Added tasker completion to " + path + ". Open a new shell to use it, or run exec " + tc.shell + ".\n"; out != want {
			t.Errorf("%s: stdout = %q, want %q", tc.shell, out, want)
		}
		if tc.shell == "bash" {
			tc.block = bashBlock(bashCompletionFiles[0])
		}
		if got := read(t, path); got != tc.block {
			t.Errorf("%s: file =\n%s", tc.shell, got)
		}
	}
}

func TestInstallKeepsTheRest(t *testing.T) {
	path := filepath.Join(shellHome(t), ".zshrc")
	older := "# >>> tasker completion >>>\nold\n# <<< tasker completion <<<\n"
	for _, tc := range []struct{ name, old, want string }{
		{"no final newline", "a", "a\n\n" + zshBlock},
		{"final newline", "a\n", "a\n\n" + zshBlock},
		{"CRLF", "a\r\n", "a\r\n\n" + zshBlock},
		{"older block", "a\n" + older + "\tb \n\nc", "a\n" + zshBlock + "\tb \n\nc"},
		{"indented block", "if x; then\n  # >>> tasker completion >>>\n  old\n\t# <<< tasker completion <<< \nfi\n", "if x; then\n" + zshBlock + "fi\n"},
		{"CRLF block", "a\r\n" + strings.ReplaceAll(older, "\n", "\r\n") + "b\r\n", "a\r\n" + zshBlock + "b\r\n"},
	} {
		write(t, path, tc.old)
		install(t, "zsh")
		if got := read(t, path); got != tc.want {
			t.Errorf("%s: file = %q, want %q", tc.name, got, tc.want)
		}
	}

	if runtime.GOOS == "windows" {
		return // no permission bits
	}
	write(t, path, "a\n")
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	install(t, "zsh")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
}

func TestInstallAgain(t *testing.T) {
	path := filepath.Join(shellHome(t), ".bashrc")
	write(t, path, "a\n")
	install(t, "bash")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	before := read(t, path)

	if out, want := install(t, "bash"), "tasker completion is already in "+path+".\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, path) != before || !fi.ModTime().Equal(old) {
		t.Error("the second run wrote the file")
	}
}

func TestInstallReplaces(t *testing.T) {
	path := filepath.Join(shellHome(t), ".bashrc")
	write(t, path, "# >>> tasker completion >>>\nold\n# <<< tasker completion <<<\n")
	if out, want := install(t, "bash"), "Updated tasker completion in "+path+". Open a new shell to use it, or run exec bash.\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	if got := read(t, path); got != bashBlock(bashCompletionFiles[0]) {
		t.Errorf("file = %q", got)
	}
}

// A marker quoted within a line is no block, and the message says so.
func TestInstallMarkerInText(t *testing.T) {
	path := filepath.Join(shellHome(t), ".zshrc")
	old := "echo '# >>> tasker completion >>>'\n"
	write(t, path, old)
	if out, want := install(t, "zsh"), "Added tasker completion to "+path+". Open a new shell to use it, or run exec zsh.\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	if got := read(t, path); got != old+"\n"+zshBlock {
		t.Errorf("file = %q", got)
	}
}

// wantCannotWrite runs the zsh installer and checks that it fails naming
// path, not the temporary file, and says what to add by hand.
func wantCannotWrite(t *testing.T, path string) {
	t.Helper()
	out, errOut, code := runCompletion(t, "zsh", "--install")
	if code != 1 || out != "" {
		t.Errorf("exit %d, stdout %q", code, out)
	}
	if !strings.HasPrefix(errOut, "tasker: cannot write "+path+": ") ||
		!strings.HasSuffix(errOut, "; add this line to it yourself:\n    source <(tasker completion zsh)\n") ||
		strings.Contains(errOut, ".tasker-") {
		t.Errorf("stderr = %q", errOut)
	}
}

// Whatever made a startup file read-only would undo the change, so the file
// is left alone.
func TestInstallReadOnlyFile(t *testing.T) {
	path := filepath.Join(shellHome(t), ".zshrc")
	write(t, path, "a\n")
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) }) // Windows cannot remove it
	wantCannotWrite(t, path)
	if got := read(t, path); got != "a\n" {
		t.Errorf("file = %q", got)
	}

	// A block that is there already needs no writing.
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	install(t, "zsh")
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	install(t, "zsh")
}

func TestInstallNoFolder(t *testing.T) {
	shellHome(t)
	missing := filepath.Join(t.TempDir(), "missing")
	t.Setenv("ZDOTDIR", missing)
	wantCannotWrite(t, filepath.Join(missing, ".zshrc"))
}

func TestInstallBrokenMarkers(t *testing.T) {
	path := filepath.Join(shellHome(t), ".bashrc")
	const begin, end = "# >>> tasker completion >>>\n", "# <<< tasker completion <<<\n"
	for _, old := range []string{begin, end, begin + end + begin + end, end + begin, begin + begin + end} {
		write(t, path, old)
		out, errOut, code := runCompletion(t, "bash", "--install")
		want := "tasker: " + path + " has unpaired or repeated tasker completion markers; remove them and run this again\n"
		if code != 1 || out != "" || errOut != want {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", old, code, out, errOut)
		}
		if got := read(t, path); got != old {
			t.Errorf("%q became %q", old, got)
		}
	}
}

func TestInstallThroughSymlink(t *testing.T) {
	path := filepath.Join(shellHome(t), ".bashrc")
	target := filepath.Join(t.TempDir(), "bashrc")
	write(t, target, "a\n")
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	install(t, "bash")
	if got, err := os.Readlink(path); err != nil || got != target {
		t.Errorf("the link is now %q, %v", got, err)
	}
	if got := read(t, target); got != "a\n\n"+bashBlock(bashCompletionFiles[0]) {
		t.Errorf("target = %q", got)
	}

	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := runCompletion(t, "bash", "--install"); code != 1 || !strings.HasPrefix(errOut, "tasker: ") {
		t.Errorf("dangling link: exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("the target of a dangling link was created")
	}
}

func TestInstallZdotdir(t *testing.T) {
	home := shellHome(t)
	zdot := t.TempDir()
	t.Setenv("ZDOTDIR", zdot)
	install(t, "zsh")
	install(t, "bash")
	if got := read(t, filepath.Join(zdot, ".zshrc")); got != zshBlock {
		t.Errorf(".zshrc = %q", got)
	}
	if got := read(t, filepath.Join(home, ".bashrc")); got != bashBlock(bashCompletionFiles[0]) {
		t.Errorf(".bashrc = %q", got)
	}
}

func TestInstallWarnings(t *testing.T) {
	home := shellHome(t)
	stubBashCompletion(t, filepath.Join(home, "missing"))
	install(t, "zsh")
	_, errOut, code := runCompletion(t, "bash", "--install")
	want := "tasker: warning: bash-completion was not found; install that package, or Tab will not work in bash\n"
	if code != 0 || errOut != want {
		t.Errorf("exit %d, stderr %q, want %q", code, errOut, want)
	}
	if got := read(t, filepath.Join(home, ".bashrc")); got != bashBlock(bashCompletionFiles[0]) {
		t.Errorf(".bashrc = %q", got)
	}

	stubTasker(t, tempFile(t, "tasker"), nil, tempFile(t, "tasker"))
	_, errOut, code = runCompletion(t, "zsh", "--install")
	if code != 0 || !strings.HasSuffix(errOut, "; your shell will run the one on PATH\n") {
		t.Errorf("other tasker: exit %d, stderr %q", code, errOut)
	}
}

func TestInstallFlags(t *testing.T) {
	home := shellHome(t)
	for _, args := range [][]string{
		{"zsh", "--install", "--no-descriptions"},
		{"fish", "--install"},
	} {
		if _, errOut, code := runCompletion(t, args...); code != 1 || !strings.HasPrefix(errOut, "tasker: ") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
	out, errOut, code := runCompletion(t, "zsh")
	if code != 0 || errOut != "" || !strings.HasPrefix(out, "#compdef tasker") {
		t.Errorf("without --install: exit %d, stderr %q, stdout %.40q", code, errOut, out)
	}
	if files, _ := os.ReadDir(home); len(files) != 0 {
		t.Errorf("files were written: %v", files)
	}
}

// Without bash-completion the block loads nothing: the script would print
// errors into the prompt on every Tab.
func TestBashBlockWithoutBashCompletion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Windows path is not a shell's")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	stubBashCompletion(t, filepath.Join(t.TempDir(), "missing"))
	script := "tasker() { echo 'echo loaded'; }\n" + completionBlock("bash") + "echo status $?\n"
	out, err := exec.Command("bash", "--norc", "-c", script).CombinedOutput()
	if got, want := string(out), "status 0\n"; err != nil || got != want {
		t.Errorf("bash printed %q (%v), want %q", got, err, want)
	}
}
