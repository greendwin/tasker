package desktop

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// maxPaste is the longest paste looked at, in bytes; no drag names that many
// files.
const maxPaste = 64 << 10

// pasteWait is how long the paths of a paste may take to translate: what was
// typed after it waits for the answer.
const pasteWait = 5 * time.Second

// ErrNotHere is a paste of nothing but full paths at which this machine has
// nothing, as a terminal on another machine pastes its files.
var ErrNotHere = errors.New("tasker: no such file on this machine")

// MayBeFiles reports whether a paste could be paths of files, judged by the
// text alone, so that any other paste need not wait for PastedFiles. Terminals
// paste a dragged file with its full path; a relative one is just text.
func MayBeFiles(text string) bool { return len(pastedLines(text)) > 0 }

// PastedFiles is the files a paste names, as a terminal pastes files
// dragged onto it: bare, quoted, escaped or as file:// addresses, on one line or
// several. It is nil unless the whole text is full paths of regular files that
// exist; the only error is ErrNotHere.
func PastedFiles(text string) ([]string, error) {
	if !MayBeFiles(text) {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), pasteWait)
	defer cancel()
	return system().pastedFiles(ctx, text)
}

func (h host) pastedFiles(ctx context.Context, text string) ([]string, error) {
	var files []string
	gone := false
	for _, line := range pastedLines(text) {
		// Some terminals quote nothing, so a whole line may be one path.
		if path, _ := h.pastedFile(ctx, line); path != "" {
			files = append(files, path)
			continue
		}
		words, ok := h.splitWords(line)
		if !ok {
			return nil, nil
		}
		for _, w := range words {
			path, notHere := h.pastedFile(ctx, w)
			if path != "" {
				files = append(files, path)
			} else if !notHere {
				return nil, nil
			}
			gone = gone || notHere
		}
	}
	switch {
	case !gone:
		return files, nil
	case len(files) > 0:
		return nil, nil
	}
	return nil, ErrNotHere
}

// pastedLines is the lines of a paste that are not blank, nil unless each
// begins as the full path of a file.
func pastedLines(text string) []string {
	if len(text) > maxPaste {
		return nil
	}
	var lines []string
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		path := strings.TrimLeft(line, `'"`)
		if !strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "file://") && !windowsPath(path) {
			return nil
		}
		lines = append(lines, line)
	}
	return lines
}

// windowsPath reports whether s begins as a path on a drive of Windows or in a
// WSL. Other network paths are left out: looking at one signs in to its server.
func windowsPath(s string) bool {
	if len(s) > 2 && s[1] == ':' && (s[2] == '\\' || s[2] == '/') {
		letter := s[0] | 0x20 // in lower case
		return 'a' <= letter && letter <= 'z'
	}
	s = strings.ToLower(s)
	return strings.HasPrefix(s, `\\wsl$\`) || strings.HasPrefix(s, `\\wsl.localhost\`)
}

// splitWords takes a line apart as a shell does, and reports whether its quotes
// are closed. A backslash is a separator in a Windows path and escapes in any
// other.
func (h host) splitWords(line string) (words []string, ok bool) {
	for rest := line; ; {
		rest = strings.TrimLeft(rest, " \t")
		if rest == "" {
			return words, true
		}
		escapes := h.goos != "windows" && !windowsPath(strings.TrimLeft(rest, `'"`))
		var word strings.Builder
		quote := byte(0)
		i := 0
		for ; i < len(rest); i++ {
			c := rest[i]
			if quote == 0 && (c == ' ' || c == '\t') {
				break
			}
			switch {
			case c == quote:
				quote = 0
			case quote == 0 && (c == '\'' || c == '"'):
				quote = c
			case c == '\\' && escapes && i+1 < len(rest) &&
				(quote == 0 || quote == '"' && strings.IndexByte("\"\\$`", rest[i+1]) >= 0):
				i++
				word.WriteByte(rest[i])
			default:
				word.WriteByte(c)
			}
		}
		if quote != 0 {
			return nil, false
		}
		words, rest = append(words, word.String()), rest[i:]
	}
}

// pastedFile is the path on this system of the regular file that p names, "" if
// it names none. notHere is that p is a full path with nothing at it; it is
// false for a folder and when the look failed.
func (h host) pastedFile(ctx context.Context, p string) (file string, notHere bool) {
	if strings.HasPrefix(p, "file://") {
		var ok bool
		var err error
		if p, ok, err = h.addressPath(p); !ok || err != nil {
			return "", err == nil // it names another machine
		}
		if windowsPath(p[1:]) {
			p = p[1:]
		}
	}
	switch windows := windowsPath(p); {
	case windows && h.wsl:
		var err error
		if p, err = h.linuxPath(ctx, p); err != nil {
			return "", false
		}
	case !windows && !strings.HasPrefix(p, "/"):
		return "", false
	case windows != (h.goos == "windows"):
		// Not looked at: to Windows, //server is a network path.
		return "", windows || !inRoot(p)
	}
	p = filepath.FromSlash(p) // an address has slashes on Windows too
	if !isFile(p) {
		_, err := os.Stat(p)
		return "", errors.Is(err, fs.ErrNotExist) && !inRoot(p)
	}
	return p, false
}

// inRoot reports whether p has nothing but the root before its name. With no
// file there it is a word such as "/fix", or a comment.
func inRoot(p string) bool { return path.Dir(path.Clean(p)) == "/" }

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// addressPath is the full path that a file: address names, with its % codes
// taken out. ok is false for any other address and for one on another host.
func (h host) addressPath(address string) (path string, ok bool, err error) {
	rest, ok := strings.CutPrefix(address, "file:")
	if on, found := strings.CutPrefix(rest, "//"); found {
		slash := max(strings.Index(on, "/"), 0)
		if !h.isHere(on[:slash]) {
			return "", false, nil
		}
		rest = on[slash:]
	}
	if !ok || !strings.HasPrefix(rest, "/") {
		return "", false, nil
	}
	path, err = url.PathUnescape(rest)
	return path, err == nil, err
}

// isHere reports whether the host of an address is this machine.
func (h host) isHere(name string) bool {
	if name == "" || strings.EqualFold(name, "localhost") {
		return true
	}
	own, err := h.hostname()
	return err == nil && strings.EqualFold(name, own)
}
