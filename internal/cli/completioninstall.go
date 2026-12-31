package cli

import (
	"errors"
	"fmt"
	"io"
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
			if shell == "bash" {
				plain, err := cmd.Flags().GetBool("no-descriptions")
				if err != nil {
					return err
				}
				return writeBashScript(e.stdout, root, !plain)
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
	text, replaced, err := withBlock(string(old), completionBlock(shell))
	if err != nil {
		return fmt.Errorf("%s %w", path, err)
	}

	if text == string(old) {
		fmt.Fprintf(e.stdout, "tasker completion is already in %s.\n", path)
	} else {
		if err := replaceFile(path, text); err != nil {
			return fmt.Errorf("cannot write %s: %w; add this line to it yourself:\n    source <(tasker completion %s)",
				path, reason(err), shell)
		}
		done := "Added tasker completion to"
		if replaced {
			done = "Updated tasker completion in"
		}
		fmt.Fprintf(e.stdout, "%s %s. Open a new shell to use it, or run exec %s.\n", done, path, shell)
	}

	if shell == "bash" && bashCompletionFile() == "" {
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
	home, err := homeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "."+shell+"rc"), nil
}

// homeDir is the user's home folder: HOME first, as the shells do. On Windows,
// UserHomeDir does not read it.
func homeDir() (string, error) {
	if home := os.Getenv("HOME"); home != "" {
		return home, nil
	}
	return os.UserHomeDir()
}

// completionBlock is what --install writes, markers included. Each shell's
// script needs functions that a startup file may not have loaded: zsh's
// compdef, and bash-completion's _get_comp_words_by_ref, without which bash
// would print an error on every Tab.
func completionBlock(shell string) string {
	load := "  (( $+functions[compdef] )) || { autoload -Uz compinit && compinit; }\n" +
		"  source <(tasker completion zsh)\n"
	if shell == "bash" {
		lib := bashCompletionFile()
		if lib == "" {
			lib = bashCompletionFiles[0] // it may be installed later
		}
		load = "  if ! declare -F _get_comp_words_by_ref >/dev/null && [[ -r '" + lib + "' ]]; then source '" + lib + "'; fi\n" +
			"  if declare -F _get_comp_words_by_ref >/dev/null; then source <(tasker completion bash); fi\n"
	}
	return blockBegin + "\n" +
		"if command -v tasker >/dev/null; then\n" +
		load +
		"fi\n" +
		blockEnd + "\n"
}

// withBlock is old with block in place of the one it has, or after its text
// when it has none; replaced says which. The markers may be indented.
func withBlock(old, block string) (text string, replaced bool, err error) {
	lines := strings.SplitAfter(old, "\n")
	begin, end, markers := -1, -1, 0
	for i, line := range lines {
		switch strings.TrimSpace(line) {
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
		return block, false, nil
	case markers == 0 && strings.HasSuffix(old, "\n"):
		return old + "\n" + block, false, nil
	case markers == 0:
		return old + "\n\n" + block, false, nil
	case markers != 2 || begin < 0 || end < begin:
		return "", false, errBrokenMarkers
	}
	return strings.Join(lines[:begin], "") + block + strings.Join(lines[end+1:], ""), true, nil
}

// replaceFile gives the file at path the content text, through a symlink and
// with its permissions kept. A failed write leaves the old file whole. A file
// that may not be written is refused, though a rename could replace it.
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
		if mode&0o200 == 0 {
			return errors.New("it is read-only")
		}
		f, err := os.OpenFile(target, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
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

// reason is err without the operation and the file a file error names, as
// that may be a temporary file the user never heard of.
func reason(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}
	if le, ok := errors.AsType[*os.LinkError](err); ok {
		return le.Err
	}
	return err
}

// bashCompletionFile is the first of bashCompletionFiles that exists, or "".
func bashCompletionFile() string {
	for _, p := range bashCompletionFiles {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Cobra's bash script escapes a candidate only when it is the only one. With
// several, bash inserts the start they share as it is, so a category name
// with a space would become two words.
const (
	escapeOnlyOne = `        if (( ${#COMPREPLY[@]} == 1 )); then
            COMPREPLY[0]=$(printf "%q" "${COMPREPLY[0]}")
        fi
`
	escapeAll = `        if (( ${#COMPREPLY[@]} > 0 )); then
            IFS=$'\n' read -ra COMPREPLY -d '' < <(printf "%q\n" "${COMPREPLY[@]}")
        fi
`
)

// writeBashScript prints Cobra's bash script with every candidate escaped.
func writeBashScript(w io.Writer, root *cobra.Command, descriptions bool) error {
	var script strings.Builder
	if err := root.GenBashCompletionV2(&script, descriptions); err != nil {
		return err
	}
	_, err := io.WriteString(w, strings.Replace(script.String(), escapeOnlyOne, escapeAll, 1))
	return err
}
