// Package editor finds the user's editor the way git does and runs it on a
// temporary file, without a shell, so it behaves the same on Windows, Linux
// and macOS.
package editor

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// ErrEmptyCommand is returned when the editor setting holds no words, so there
// is nothing to run.
var ErrEmptyCommand = errors.New("tasker: the editor command is empty")

// ErrUnterminatedQuote is returned when the editor setting opens a quote it
// never closes, which would otherwise swallow the rest of the command silently.
var ErrUnterminatedQuote = errors.New("tasker: the editor command has an unterminated quote")

// ErrEditorNotFound is returned when the editor git names is not a program
// that can be found, so nothing could run.
var ErrEditorNotFound = errors.New("editor not found")

// NotFoundError names the editor that was looked for and how to set
// another.
type NotFoundError struct{ Name string }

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("tasker: editor %q not found; set one with git config --global core.editor \"<command>\" or the EDITOR variable", e.Name)
}

func (e *NotFoundError) Is(target error) bool { return target == ErrEditorNotFound }

// lookPath finds a program the way exec.Command will; a variable so tests can
// accept editors that are not installed.
var lookPath = exec.LookPath

// Split turns an editor setting into argv without a shell. Whitespace separates
// words, single or double quotes group them, and a backslash is an ordinary
// character so that Windows paths such as C:\Program Files\... survive intact.
func Split(s string) ([]string, error) {
	var (
		args  []string
		cur   strings.Builder
		quote rune
		has   bool // cur holds a word, possibly an empty quoted one
	)
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			has = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if has {
				args = append(args, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if quote != 0 {
		return nil, ErrUnterminatedQuote
	}
	if has {
		args = append(args, cur.String())
	}
	if len(args) == 0 {
		return nil, ErrEmptyCommand
	}
	return args, nil
}

// Command resolves the editor with `git var GIT_EDITOR` run in dir, so that
// GIT_EDITOR, core.editor, VISUAL, EDITOR and git's default apply in git's own
// order, and returns it split into argv. The program must be one tasker can
// start: git's default vi that is not runnable becomes the vim Git for
// Windows ships (its vi is a sh script); any other program that cannot be
// found is ErrEditorNotFound, so the user hears it before any edit starts.
func Command(dir string) ([]string, error) {
	cmd := exec.Command("git", "var", "GIT_EDITOR")
	cmd.Dir = dir
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.Join(strings.Fields(stderr.String()), " ")
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("tasker: cannot find an editor: %s", msg)
	}
	argv, err := Split(strings.TrimSpace(string(out)))
	if err != nil {
		return nil, err
	}
	if _, err := lookPath(argv[0]); err == nil {
		return argv, nil
	}
	if argv[0] == "vi" || argv[0] == "vim" {
		if vim, ok := gitVim(dir); ok {
			argv[0] = vim
			return argv, nil
		}
	}
	return nil, &NotFoundError{Name: argv[0]}
}

// Clean normalises text an editor saved so it can be compared and validated:
// a leading UTF-8 BOM is dropped, CRLF and lone CR become LF, and trailing
// whitespace is trimmed. Leading whitespace is kept because it can be content.
func Clean(s string) string {
	s = strings.TrimPrefix(s, "\uFEFF")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimRight(s, " \t\n")
}

// File is a temporary markdown file the editor works on.
type File struct {
	path string
}

// NewFile creates a temporary file holding text, for the editor to change.
func NewFile(text string) (*File, error) {
	f, err := os.CreateTemp("", "tasker-*.md")
	if err != nil {
		return nil, fmt.Errorf("tasker: cannot create a temporary file: %w", err)
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, fmt.Errorf("tasker: cannot write a temporary file: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return nil, fmt.Errorf("tasker: cannot write a temporary file: %w", err)
	}
	return &File{path: f.Name()}, nil
}

// Path is where the file lives, for callers that need to show or inspect it.
func (f *File) Path() string { return f.path }

// Cmd builds the command that opens the file: argv as given, then the file's
// path as the last argument. The caller decides how to run it.
func (f *File) Cmd(argv []string) *exec.Cmd {
	args := append(append([]string{}, argv[1:]...), f.path)
	return exec.Command(argv[0], args...)
}

// Read returns the file's current contents after Clean, as the editor left them.
func (f *File) Read() (string, error) {
	b, err := os.ReadFile(f.path)
	if err != nil {
		return "", fmt.Errorf("tasker: cannot read the edited file: %w", err)
	}
	return Clean(string(b)), nil
}

// Remove deletes the temporary file once the edit is over.
func (f *File) Remove() error { return os.Remove(f.path) }

// DropBlankLines removes the blank lines that open s, keeping the indent of
// the first line with text: leading whitespace can be content, as in a code
// block. The end of s was already trimmed by Clean.
func DropBlankLines(s string) string {
	for {
		line, rest, ok := strings.Cut(s, "\n")
		if !ok || strings.TrimSpace(line) != "" {
			if strings.TrimSpace(s) == "" {
				return ""
			}
			return s
		}
		s = rest
	}
}

// TaskText is what the editor opens a task on: a markdown heading with the
// title, a blank line, then the description.
func TaskText(title, desc string) string { return "# " + title + "\n\n" + desc }

// ParseTaskText reads TaskText back from s, which Clean has already been
// through. The first line with text is the title when it is a top-level
// heading ("# Title", "#Title"; "## Sub" is not one), and the rest, with its
// opening blank lines dropped, is the description. Without such a line
// hasTitle is false and the whole text is the description, so deleting the
// heading leaves the title as it was. An empty heading is a title of "",
// which the write refuses.
func ParseTaskText(s string) (title string, hasTitle bool, desc string) {
	s = DropBlankLines(s)
	line, rest, _ := strings.Cut(s, "\n")
	// The heading is judged on the line as written: an indented "#..." is
	// description text (code, say), not a title.
	if !strings.HasPrefix(line, "#") || strings.HasPrefix(line, "##") {
		return "", false, s
	}
	return strings.TrimSpace(strings.TrimPrefix(line, "#")), true, DropBlankLines(rest)
}
