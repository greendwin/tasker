package desktop

import (
	"context"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/picture"
)

// maxPaste is the longest paste looked at, in bytes; no drag names that many
// files.
const maxPaste = 64 << 10

// pasteWait is how long the paths of a paste may take to translate: what was
// typed after it waits for the answer.
const pasteWait = 5 * time.Second

// MayBeFiles reports whether a paste could be paths of files, judged by the
// text alone, so that any other paste need not wait for PastedImages. Terminals
// paste a dragged file with its full path; a relative one is just text.
func MayBeFiles(text string) bool { return len(pastedLines(text)) > 0 }

// PastedImages is the image files a paste names, as a terminal pastes files
// dragged onto it: bare, quoted, escaped or as file:// addresses, on one line or
// several. It is nil unless the whole text is paths of files that exist and hold
// an accepted format.
func PastedImages(text string) []string {
	if !MayBeFiles(text) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), pasteWait)
	defer cancel()
	return system().pastedImages(ctx, text)
}

func (h host) pastedImages(ctx context.Context, text string) []string {
	var images []string
	for _, line := range pastedLines(text) {
		// Some terminals quote nothing, so a whole line may be one path.
		if path := h.pastedImage(ctx, line); path != "" {
			images = append(images, path)
			continue
		}
		words, ok := h.splitWords(line)
		if !ok {
			return nil
		}
		for _, w := range words {
			path := h.pastedImage(ctx, w)
			if path == "" {
				return nil
			}
			images = append(images, path)
		}
	}
	return images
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

// pastedImage is the path on this system of the image file that p names, "" if
// it names none.
func (h host) pastedImage(ctx context.Context, p string) string {
	if uri, ok := strings.CutPrefix(p, "file://"); ok {
		var err error
		p, err = url.PathUnescape(strings.TrimPrefix(uri, "localhost"))
		if err != nil || !strings.HasPrefix(p, "/") {
			return ""
		}
		if windowsPath(p[1:]) {
			p = p[1:]
		}
	}
	switch windows := windowsPath(p); {
	case windows && h.wsl:
		out, exit, err := h.run(ctx, "wslpath", "-u", p)
		if err != nil || exit != 0 {
			return ""
		}
		p = strings.TrimRight(string(out), "\r\n")
	case windows != (h.goos == "windows"), !windows && !strings.HasPrefix(p, "/"):
		return ""
	}
	p = filepath.FromSlash(p) // an address has slashes on Windows too
	if !holdsImage(p) {
		return ""
	}
	return p
}

// holdsImage reports whether path is a file that begins as an image. Anything
// but a regular file with something in it is not opened, as reading it may
// never end.
func holdsImage(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	start := make([]byte, 16) // longer than any signature
	n, _ := io.ReadFull(f, start)
	_, ok := picture.Sniff(start[:n])
	return ok
}
