package desktop

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// pasteHost is this system without WSL, on which running anything is an error.
func pasteHost(t *testing.T) host {
	t.Helper()
	h, _ := fakeHost(runtime.GOOS, nil, nil, func(argv []string) ([]byte, int, error) {
		t.Errorf("ran %q", argv)
		return nil, 1, nil
	})
	return h
}

func pastedFile(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPastedFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := pastedFile(t, dir, "a.png", pngData), pastedFile(t, dir, "a b.png", jpegData)
	text, empty := pastedFile(t, dir, "crash.log", "some text"), pastedFile(t, dir, "empty.txt", "")
	quote := pastedFile(t, dir, "it's.gif", gifData)
	uri := func(path string) string {
		path = filepath.ToSlash(path)
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		return "file://" + (&url.URL{Path: path}).EscapedPath()
	}
	escaped := strings.ReplaceAll(b, " ", `\ `)

	for _, c := range []struct {
		name, text string
		want       []string
		notHere    bool
		posix      bool // a backslash escapes, which it does not on Windows
	}{
		{name: "bare", text: a, want: []string{a}},
		{name: "text file", text: text, want: []string{text}},
		{name: "empty file", text: empty, want: []string{empty}},
		{name: "two quoted", text: "'" + text + "' '" + empty + "'", want: []string{text, empty}},
		{name: "as herdr sends it", text: a + " ", want: []string{a}},
		{name: "single quotes", text: "'" + b + "'", want: []string{b}},
		{name: "double quotes", text: `"` + b + `"`, want: []string{b}},
		{name: "escaped", text: escaped, want: []string{b}, posix: true},
		{name: "a quote in quotes", text: strings.ReplaceAll("'"+quote+"'", "it's", `it'\''s`), want: []string{quote}, posix: true},
		{name: "spaces and quotes as they are", text: b + "\n" + quote, want: []string{b, quote}},
		{name: "two on a line", text: a + "  '" + b + "'", want: []string{a, b}},
		{name: "one a line", text: "\n" + a + "\r\n'" + b + "'\r" + a + "\n", want: []string{a, b, a}},
		{name: "address", text: uri(b), want: []string{b}},
		{name: "address with a host", text: strings.Replace(uri(b), "file://", "file://localhost", 1), want: []string{b}},

		{name: "address with this host", text: strings.Replace(uri(b), "file://", "file://desk", 1), want: []string{b}},

		{name: "another host", text: strings.Replace(uri(b), "file://", "file://example.com", 1), notHere: true},
		{name: "broken address", text: "file:///%zz.png"},
		{name: "missing file", text: a + "x", notHere: true},
		{name: "two missing", text: "'" + b + "x' " + a + "x\n" + a + "y", notHere: true},
		{name: "one of two missing", text: a + " " + a + "x"},
		{name: "folder and missing", text: a + "x\n" + dir},
		{name: "missing with prose", text: a + ":12: some error"},
		{name: "a comment", text: "// a comment"},
		{name: "a C comment", text: "/* c */"},
		{name: "a command", text: "/compact"},
		{name: "folder", text: dir},
		{name: "file and folder", text: text + "\n" + dir},
		{name: "prose", text: "fix the login"},
		{name: "prose with a path", text: "see " + a},
		{name: "a path with prose", text: a + " is wrong"},
		{name: "file and prose line", text: a + "\nis wrong"},
		{name: "open quote", text: "'" + a},
		{name: "relative", text: "clipboard_test.go"},
		{name: "nothing", text: " \n"},
		{name: "too long", text: a + strings.Repeat(" ", 64<<10)},
	} {
		if c.posix && runtime.GOOS == "windows" {
			continue
		}
		got, err := pasteHost(t).pastedFiles(t.Context(), c.text)
		if !slices.Equal(got, c.want) || err != nil && err != ErrNotHere || (err != nil) != c.notHere {
			t.Errorf("%s: %q gives %q, %v; want %q, not here %v", c.name, c.text, got, err, c.want, c.notHere)
		}
	}
}

// To Windows //x is a path to the server x, which a look would sign in to. The
// path here is one of this machine that is written alike.
func TestPasteLooksAtNoServer(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("no path names a server")
	}
	text := "//./" + pastedFile(t, t.TempDir(), "a.png", pngData)
	if !isFile(text) {
		t.Fatalf("%q is no file, which proves nothing", text)
	}
	if got, err := pasteHost(t).pastedFiles(t.Context(), text); got != nil || err != nil {
		t.Errorf("%q was looked at: %q, %v", text, got, err)
	}
}

func TestPastedFilesWSL(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("WSL has the paths of Linux")
	}
	dir := t.TempDir()
	a, b := pastedFile(t, dir, "a.png", pngData), pastedFile(t, dir, "a b.png", pngData)
	h, calls := fakeHost("linux", nil, nil, func(argv []string) ([]byte, int, error) {
		name := argv[len(argv)-1]
		name = name[strings.LastIndexAny(name, `\/`)+1:]
		return []byte(filepath.Join(dir, name) + "\n"), 0, nil
	})
	h.wsl = true
	for text, want := range map[string][]string{
		`C:\x\a b.png`:                   {b},
		`"C:\x\a b.png" C:\x\a.png`:      {b, a},
		`file:///C:/x/a%20b.png`:         {b},
		`\\wsl.localhost\Ubuntu\x\a.png`: {a},
		`C:\x\none.png`:                  nil,
		`\\server\share\a.png`:           nil, // looking would sign in there
		a:                                {a},
	} {
		got, err := h.pastedFiles(t.Context(), text)
		if !slices.Equal(got, want) || (err == ErrNotHere) != (text == `C:\x\none.png`) {
			t.Errorf("%q gives %q, %v; want %q", text, got, err, want)
		}
	}
	for _, c := range *calls {
		if len(c.argv) != 3 || c.argv[0] != "wslpath" || c.argv[1] != "-u" {
			t.Errorf("ran %q", c.argv)
		}
	}
	if !slices.ContainsFunc(*calls, func(c call) bool { return c.argv[2] == `C:\x\a b.png` }) {
		t.Errorf("the path was not handed over as it is: %q", *calls)
	}

	h.run = func(context.Context, ...string) ([]byte, int, error) { return nil, 1, nil }
	if got, err := h.pastedFiles(t.Context(), `C:\x\a.png`); got != nil || err != nil {
		t.Errorf("without an answer of wslpath: %q, %v", got, err)
	}

	h.run = nil // which would panic
	h.wsl = false
	if got, err := h.pastedFiles(t.Context(), `C:\x\a.png`); got != nil || err != ErrNotHere {
		t.Errorf("a Windows path on Linux gives %q, %v", got, err)
	}
}

func TestMayBeFiles(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"/x/a.png ": true, "'/x/a b.png'": true, `"C:\x\a.png"`: true, "file:///x/a.png": true, "/x/a.png\n/x/b.png": true,
		"": false, " \n": false, "fix the login": false, "a.png": false, "see /x/a.png": false,
		"/x/a.png\nis wrong": false, "https://x.org/a.png": false, `\\server\share\a.png`: false,
		"/x" + strings.Repeat(" ", 64<<10): false,
	} {
		if got := MayBeFiles(text); got != want {
			t.Errorf("MayBeFiles(%.30q) = %v", text, got)
		}
	}
}
