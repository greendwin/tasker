package cli

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
	"github.com/greendwin/tasker/internal/tui"
)

// TestTUIHeldSignalLeavesQuittingToTheTUI: bubbletea quits on its own after
// the running update and restores the terminal, so a signal held during a TUI
// write neither exits nor prints; once the TUI returns, a held signal exits
// again. A TUI that fails to start still turns CallerExits off.
func TestTUIHeldSignalLeavesQuittingToTheTUI(t *testing.T) {
	cases := []struct {
		name     string
		tuiErr   error
		wantCode func(int) bool
		wantErr  string
	}{
		{"returns", nil, func(c int) bool { return c == 0 }, ""},
		{"fails to start", errors.New("tui failed"), func(c int) bool { return c != 0 }, "tui failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := testrepo.New(t)
			var exits []int
			send, restore := interrupt.FakeForTest(func(c int) { exits = append(exits, c) })
			defer restore()
			var notices bytes.Buffer
			defer interrupt.NoticesToForTest(&notices)()

			program := func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
				release := interrupt.Hold()
				send(os.Interrupt)
				release()
				return tc.tuiErr
			}

			var out, errOut bytes.Buffer
			if code := runAs(&env{terminal: terminals(&out), tuiProgram: program}, []string{"--color", "never", "tui"}, &out, &errOut, dir); !tc.wantCode(code) {
				t.Fatalf("exit %d, stderr %q", code, errOut.String())
			}
			if !strings.Contains(errOut.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want %q", errOut.String(), tc.wantErr)
			}
			if len(exits) != 0 {
				t.Errorf("exits during the TUI = %v, want none", exits)
			}
			if notices.Len() != 0 {
				t.Errorf("a signal during a TUI write printed %q, want nothing", notices.String())
			}

			release := interrupt.Hold()
			send(os.Interrupt)
			release()
			if len(exits) != 1 || exits[0] != 130 {
				t.Errorf("exits after the TUI = %v, want [130]", exits)
			}
			if !strings.Contains(notices.String(), "tasker: interrupted after the write finished") {
				t.Errorf("notices after the TUI = %q, want the interrupted notice", notices.String())
			}
		})
	}
}

// A signal that ended the TUI ends tasker as it ends tasker mcp: with the
// signal's status and tasker's own message.
func TestTUIInterruptedExitStatus(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		sig  os.Signal
		code int
	}{{os.Interrupt, 130}, {syscall.SIGTERM, 143}} {
		program := func(tui.Source, tui.Options, io.Reader, io.Writer) error {
			return &tui.SignalError{Signal: c.sig}
		}
		var out, errOut bytes.Buffer
		code := runAs(&env{terminal: terminals(&out), tuiProgram: program}, []string{"--color", "never", "tui"}, &out, &errOut, testrepo.New(t))
		if code != c.code || errOut.String() != "tasker: interrupted\n" {
			t.Errorf("%v: exit %d, stderr %q; want %d and the interrupt", c.sig, code, errOut.String(), c.code)
		}
	}
}

// The key window shows the version `tasker --version` prints.
func TestTUIGetsTheVersion(t *testing.T) {
	dir := testrepo.New(t)
	prev := version
	t.Cleanup(func() { version = prev })
	version = "v1.2.3"
	var got string
	program := func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
		got = o.Version
		return nil
	}

	var out, errOut bytes.Buffer
	if code := runAs(&env{terminal: terminals(&out), tuiProgram: program}, []string{"tui"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if got != "1.2.3" {
		t.Errorf("Options.Version = %q, want 1.2.3", got)
	}
}

// tuiOptions is what tasker tui gives the TUI; clipboard is what it reads.
func tuiOptions(t *testing.T, clipboard func(context.Context) (desktop.Content, error)) tui.Options {
	t.Helper()
	var got tui.Options
	program := func(_ tui.Source, o tui.Options, _ io.Reader, _ io.Writer) error {
		got = o
		return nil
	}
	var out, errOut bytes.Buffer
	e := &env{terminal: terminals(&out), tuiProgram: program, clipboard: clipboard}
	if code := runAs(e, []string{"tui"}, &out, &errOut, testrepo.New(t)); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	return got
}

func TestTUIReadsTheClipboard(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	var held desktop.Content
	var readErr error
	read := tuiOptions(t, func(context.Context) (desktop.Content, error) { return held, readErr }).ReadClipboard

	held.Image = buf.Bytes()
	if got, err := read(); err != nil || len(got) != 1 || got[0].Width != 3 || got[0].Height != 2 || got[0].Name != "" {
		t.Errorf("read %+v, %v; want the image, without a name", got, err)
	}
	held.Image = []byte("text")
	if _, err := read(); !errors.Is(err, picture.ErrUnknownFormat) {
		t.Errorf("no image: %v", err)
	}
	for _, c := range []struct{ err, want error }{
		{desktop.ErrNothing, desktop.ErrNothing},
		{desktop.ErrText, desktop.ErrText},
		{context.DeadlineExceeded, errClipboardSlow},
	} {
		readErr = c.err
		if _, err := read(); !errors.Is(err, c.want) {
			t.Errorf("%v: got %v, want %v", c.err, err, c.want)
		}
	}
}

func TestReadClipboardOneInTheWay(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := func(name string, size int) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good, folder := file("notes.md", 3), filepath.Join(dir, "a folder")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	read := func(paths ...string) ([]attachment.Prepared, error) {
		e := &env{clipboard: clipboardOf(desktop.Content{Files: paths}, nil)}
		return e.readClipboard(t.Context())
	}
	// A copied file keeps its name, whatever it is.
	if got, err := read(good, file("herdr-paste-12.png", 0)); err != nil || len(got) != 2 ||
		got[0].Name != "notes.md" || len(got[0].Data) != 3 || got[1].Name != "herdr-paste-12.png" {
		t.Errorf("read %+v, %v", got, err)
	}
	for _, c := range []struct {
		path  string
		words []string
	}{
		{folder, []string{"a folder is a folder"}},
		{file("big.log", 6<<20), []string{"big.log", "6.0 MB", "5 MB"}},
		{filepath.Join(dir, "gone.txt"), []string{"gone.txt"}},
	} {
		got, err := read(good, c.path)
		if got != nil || err == nil {
			t.Errorf("%s: read %d files, %v", c.path, len(got), err)
			continue
		}
		for _, w := range c.words {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q lacks %q", c.path, err, w)
			}
		}
	}
}

// Files copied or pasted together are all held in memory, so there is a bound
// on what they take, looked at before any is read.
func TestFilesTogetherTooLarge(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		// No picture: reading it would give another error.
		if err := os.Truncate(path, 40<<20); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	const want = "tasker: the files take 120.0 MB together, more than the 100 MB that can be attached at once"
	e := &env{clipboard: clipboardOf(desktop.Content{Files: paths}, nil)}
	if got, err := e.readClipboard(t.Context()); got != nil || err == nil || err.Error() != want {
		t.Errorf("clipboard: %d files, %v; want %q", len(got), err, want)
	}
	if got, err := readPasted(strings.Join(paths, "\n")); got != nil || err == nil || err.Error() != want {
		t.Errorf("paste: %d files, %v; want %q", len(got), err, want)
	}
	e.clipboard = clipboardOf(desktop.Content{Files: paths[:2]}, nil)
	if _, err := e.readClipboard(t.Context()); err == nil || !strings.Contains(err.Error(), "a.png takes 40.0 MB") {
		t.Errorf("80 MB: %v; want the limit of one file", err)
	}
}

// The name of a file may hold what a terminal acts on.
func TestPrepareFileErrorsAreSafe(t *testing.T) {
	t.Parallel()
	const bad = "a\x1b[31m\u202e.txt"
	folder := filepath.Join(t.TempDir(), "x")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{folder, filepath.Join(folder, bad)} { // refused, and not there
		_, err := prepareFile(path, bad, attachFlags{})
		if err == nil || strings.ContainsAny(err.Error(), "\x1b\u202e") || !strings.Contains(err.Error(), "a[31m.txt") && path == folder {
			t.Errorf("%q: got %q", path, err)
		}
	}
}

func TestTUIReadsPastedFiles(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	read := tuiOptions(t, nil).ReadPasted

	for name, want := range map[string]string{
		"herdr-paste-1798638165141669100.png": "",
		"herdr-paste-notes.png":               "herdr-paste-notes.png",
		"herdr-paste-12-old.png":              "herdr-paste-12-old.png",
		"my-herdr-paste-12.png":               "my-herdr-paste-12.png",
		"______________2026-12-30_164217.png": "______________2026-12-30_164217.png",
	} {
		imgs, err := read(file(name, buf.Bytes()) + " ")
		if err != nil || len(imgs) != 1 || imgs[0].Width != 3 || imgs[0].Name != want {
			t.Errorf("%s: %+v, %v; want one file named %q", name, imgs, err, want)
		}
	}

	text := file("crash.log", []byte("text"))
	if got, err := read(text); err != nil || len(got) != 1 || got[0].IsImage() || got[0].Name != "crash.log" || string(got[0].Data) != "text" {
		t.Errorf("a text file: %v, %v", got, err)
	}
	if got, err := read(text + " is wrong"); got != nil || err != nil {
		t.Errorf("a path with prose: %v, %v", got, err)
	}

	a, huge := file("a.png", buf.Bytes()), file("huge.png", buf.Bytes())
	if err := os.Truncate(huge, 50<<20+1); err != nil {
		t.Fatal(err)
	}
	imgs, err := read("'" + a + "' '" + huge + "'")
	if want := "tasker: huge.png takes 50.1 MB; the limit for a file is 50 MB"; imgs != nil || err == nil || err.Error() != want {
		t.Errorf("a huge file: %v, %v; want %q", imgs, err, want)
	}
	broken := file("broken.png", buf.Bytes()[:20])
	// What cannot be shown is an ordinary file.
	if got, err := read("'" + a + "' '" + broken + "'"); err != nil || len(got) != 2 || got[1].IsImage() || got[1].Name != "broken.png" {
		t.Errorf("a broken file: %v, %v", got, err)
	}
}

func TestTUIOpensFiles(t *testing.T) {
	var opened []task.FileContent
	StubViewer(t, func(files []task.FileContent) error { opened = files; return nil })
	if err := tuiOptions(t, nil).OpenImages([]task.FileContent{{Name: "a.png"}}); err != nil || len(opened) != 1 {
		t.Errorf("opened %v, %v", opened, err)
	}
}
