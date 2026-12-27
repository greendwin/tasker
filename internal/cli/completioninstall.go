package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/render"
)

// The lines around what --install writes into a shell's startup file: what is
// between them is tasker's to replace, the rest of the file is the user's.
const (
	blockBegin = "# >>> tasker completion >>>"
	blockEnd   = "# <<< tasker completion <<<"
)

var errBrokenMarkers = errors.New("has unpaired or repeated tasker completion markers; remove them and run this again")

// bashCompletionFiles is where systems and Homebrew keep bash-completion,
// which the bash script calls; a variable so a test can say it is missing.
var bashCompletionFiles = []string{
	"/usr/share/bash-completion/bash_completion",
	"/etc/bash_completion",
	"/usr/local/share/bash-completion/bash_completion",
	"/usr/local/etc/profile.d/bash_completion.sh",
	"/opt/homebrew/etc/profile.d/bash_completion.sh",
	"/home/linuxbrew/.linuxbrew/etc/profile.d/bash_completion.sh",
	"/usr/local/etc/bash_completion",
	"/opt/homebrew/etc/bash_completion",
}

// addCompletionInstall gives Cobra's `completion bash` and `completion zsh`
// the flag --install. Cobra's commands keep the output root has now, so call
// it after SetOut.
func addCompletionInstall(e *env, root *cobra.Command) {
	root.InitDefaultCompletionCmd()
	for _, shell := range []string{"bash", "zsh"} {
		cmd, _, err := root.Find([]string{"completion", shell})
		if err != nil || cmd.Name() != shell {
			panic("no command completion " + shell)
		}
		var install bool
		cmd.Flags().BoolVar(&install, "install", false, "set completion up in the shell's startup file")
		cmd.MarkFlagsMutuallyExclusive("install", "no-descriptions")
		cmd.Long = completionHelp(shell)
		printScript := cmd.RunE
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			if install {
				return installCompletion(e, shell)
			}
			return printScript(cmd, args)
		}
	}
}

func completionHelp(shell string) string {
	file, needs := "~/.zshrc (in $ZDOTDIR when that is set)", ""
	if shell == "bash" {
		file, needs = "~/.bashrc", "\n\nThe script needs the package bash-completion."
	}
	return fmt.Sprintf("Print the completion script for %[1]s, or set completion up with --install.\n\n"+
		"To set it up for every new shell, run once:\n\n"+
		"    tasker completion %[1]s --install\n\n"+
		"It adds a marked block to %[2]s;\n"+
		"delete the block to undo it. Running it again changes nothing.\n\n"+
		"To load completion into the current shell alone:\n\n"+
		"    source <(tasker completion %[1]s)%[3]s", shell, file, needs)
}

// installCompletion puts the completion block into shell's startup file and
// warns about what would keep it from working.
func installCompletion(e *env, shell string) error {
	path, err := startupFile(shell)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	text, err := withBlock(string(old), completionBlock(shell))
	if err != nil {
		return fmt.Errorf("%s %w", path, err)
	}

	if text == string(old) {
		fmt.Fprintf(e.stdout, "tasker completion is already in %s.\n", path)
	} else {
		if err := replaceFile(path, text); err != nil {
			return err
		}
		done := "Added tasker completion to"
		if strings.Contains(string(old), blockBegin) {
			done = "Updated tasker completion in"
		}
		fmt.Fprintf(e.stdout, "%s %s. Open a new shell to use it.\n", done, path)
	}

	if shell == "bash" && !anyExists(bashCompletionFiles) {
		printWarning(e, "bash-completion was not found; install that package, or Tab will not work in bash")
	}
	if text, fix := pathWarning("your shell will run"); text != "" {
		if fix != "" {
			text += ":\n    " + render.NewStyles(e.colorFor(e.stderr)).Command(fix)
		}
		printWarning(e, text)
	}
	return nil
}

// startupFile is the file shell reads when an interactive one starts.
func startupFile(shell string) (string, error) {
	if dir := os.Getenv("ZDOTDIR"); shell == "zsh" && dir != "" {
		return filepath.Join(dir, ".zshrc"), nil
	}
	// HOME first, as the shells do: on Windows, UserHomeDir does not read it.
	home := os.Getenv("HOME")
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(home, "."+shell+"rc"), nil
}

// completionBlock is what --install writes, markers included. In zsh the
// script needs compdef, which a startup file without compinit does not have.
func completionBlock(shell string) string {
	compinit := ""
	if shell == "zsh" {
		compinit = "  (( $+functions[compdef] )) || { autoload -Uz compinit && compinit; }\n"
	}
	return blockBegin + "\n" +
		"if command -v tasker >/dev/null; then\n" +
		compinit +
		"  source <(tasker completion " + shell + ")\n" +
		"fi\n" +
		blockEnd + "\n"
}

// withBlock is old with block in place of the one it has, or after its text
// when it has none.
func withBlock(old, block string) (string, error) {
	lines := strings.SplitAfter(old, "\n")
	begin, end, markers := -1, -1, 0
	for i, line := range lines {
		switch strings.TrimRight(line, "\r\n") {
		case blockBegin:
			begin = i
			markers++
		case blockEnd:
			end = i
			markers++
		}
	}
	switch {
	case markers == 0 && old == "":
		return block, nil
	case markers == 0 && strings.HasSuffix(old, "\n"):
		return old + "\n" + block, nil
	case markers == 0:
		return old + "\n\n" + block, nil
	case markers != 2 || begin < 0 || end < begin:
		return "", errBrokenMarkers
	}
	return strings.Join(lines[:begin], "") + block + strings.Join(lines[end+1:], ""), nil
}

// replaceFile gives the file at path the content text, through a symlink and
// with its permissions kept. A failed write leaves the old file whole.
func replaceFile(path, text string) error {
	mode := fs.FileMode(0o644)
	if _, err := os.Lstat(path); err == nil {
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		fi, err := os.Stat(target)
		if err != nil {
			return err
		}
		path, mode = target, fi.Mode().Perm()
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tasker-*")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(text)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

func anyExists(paths []string) bool {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}
