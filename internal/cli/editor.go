package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/greendwin/tasker/internal/editor"
	"github.com/mattn/go-isatty"
)

// interactive reports whether someone is at a terminal to work an editor:
// stdin and stdout both a terminal. An agent or a script running tasker has
// neither, and an editor started for it would wait forever. A variable so
// tests can say either.
var interactive = func() bool {
	return isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd())
}

// runEditor opens text in git's editor — the one `git commit` would use,
// found the way the TUI finds it — and returns what was saved, cleaned by
// editor.Clean. A variable so tests can stand in for the editor without a
// shell.
var runEditor = func(dir, text string) (string, error) {
	argv, err := editor.Command(dir)
	if err != nil {
		return "", err
	}
	f, err := editor.NewFile(text)
	if err != nil {
		return "", err
	}
	defer f.Remove()

	cmd := f.Cmd(argv)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("tasker: the editor failed: %w", err)
	}
	return f.Read()
}

// editorText is what the editor opens on: the task as a commit message, the
// title on the first line and the description after a blank one.
func editorText(title, desc string) string { return title + "\n\n" + desc }

// parseEditorText reads editorText back: the first line is the title, and the
// rest, with its opening blank lines dropped, is the description.
func parseEditorText(s string) (title, desc string) {
	title, rest, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(title), editor.DropBlankLines(rest)
}
