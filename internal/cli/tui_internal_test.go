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

			prev := runTUIProgram
			t.Cleanup(func() { runTUIProgram = prev })
			runTUIProgram = func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
				release := interrupt.Hold()
				send(os.Interrupt)
				release()
				return tc.tuiErr
			}

			var out, errOut bytes.Buffer
			asTerminal(t, &out)
			if code := Run([]string{"--color", "never", "tui"}, &out, &errOut, dir); !tc.wantCode(code) {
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
	prev := runTUIProgram
	t.Cleanup(func() { runTUIProgram = prev })
	for _, c := range []struct {
		sig  os.Signal
		code int
	}{{os.Interrupt, 130}, {syscall.SIGTERM, 143}} {
		runTUIProgram = func(tui.Source, tui.Options, io.Reader, io.Writer) error {
			return &tui.SignalError{Signal: c.sig}
		}
		var out, errOut bytes.Buffer
		asTerminal(t, &out)
		code := Run([]string{"--color", "never", "tui"}, &out, &errOut, testrepo.New(t))
		if code != c.code || errOut.String() != "tasker: interrupted\n" {
			t.Errorf("%v: exit %d, stderr %q; want %d and the interrupt", c.sig, code, errOut.String(), c.code)
		}
	}
}

// The key window shows the version `tasker --version` prints.
func TestTUIGetsTheVersion(t *testing.T) {
	dir := testrepo.New(t)
	prev, prevVersion := runTUIProgram, version
	t.Cleanup(func() { runTUIProgram, version = prev, prevVersion })
	version = "v1.2.3"
	var got string
	runTUIProgram = func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
		got = o.Version
		return nil
	}

	var out, errOut bytes.Buffer
	asTerminal(t, &out)
	if code := Run([]string{"tui"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if got != "1.2.3" {
		t.Errorf("Options.Version = %q, want 1.2.3", got)
	}
}

// tuiOptions is what tasker tui gives the TUI.
func tuiOptions(t *testing.T) tui.Options {
	t.Helper()
	prev := runTUIProgram
	t.Cleanup(func() { runTUIProgram = prev })
	var got tui.Options
	runTUIProgram = func(_ tui.Source, o tui.Options, _ io.Reader, _ io.Writer) error {
		got = o
		return nil
	}
	var out, errOut bytes.Buffer
	asTerminal(t, &out)
	if code := Run([]string{"tui"}, &out, &errOut, testrepo.New(t)); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	return got
}

func TestTUIReadsTheClipboard(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	data, readErr := buf.Bytes(), error(nil)
	StubClipboard(t, func() ([]byte, error) { return data, readErr })
	read := tuiOptions(t).ReadClipboard

	if img, err := read(); err != nil || img.Width != 3 || img.Height != 2 || len(img.Data) == 0 || img.Name != "" {
		t.Errorf("read %+v, %v; want the image, without a name", img, err)
	}
	data = []byte("text")
	if _, err := read(); !errors.Is(err, picture.ErrUnknownFormat) {
		t.Errorf("text: %v", err)
	}
	for _, c := range []struct{ err, want error }{
		{desktop.ErrNoImage, desktop.ErrNoImage},
		{context.DeadlineExceeded, errClipboardSlow},
	} {
		readErr = c.err
		if _, err := read(); !errors.Is(err, c.want) {
			t.Errorf("%v: got %v, want %v", c.err, err, c.want)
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
	read := tuiOptions(t).ReadPasted

	for name, want := range map[string]string{
		"herdr-paste-1798638165141669100.png": "",
		"herdr-paste-notes.png":               "herdr-paste-notes.png",
		"herdr-paste-12-old.png":              "herdr-paste-12-old.png",
		"my-herdr-paste-12.png":               "my-herdr-paste-12.png",
		"______________2026-12-30_164217.png": "______________2026-12-30_164217.png",
	} {
		imgs, err := read(file(name, buf.Bytes()) + " ")
		if err != nil || len(imgs) != 1 || imgs[0].Width != 3 || imgs[0].Name != want {
			t.Errorf("%s: %+v, %v; want one image named %q", name, imgs, err, want)
		}
	}

	text := file("text.png", []byte("text"))
	if imgs, err := read(text); imgs != nil || err != nil {
		t.Errorf("a text file: %v, %v", imgs, err)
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
	if _, err := read("'" + a + "' '" + broken + "'"); err == nil || !strings.HasPrefix(err.Error(), "tasker: broken.png: the image cannot be read") {
		t.Errorf("a broken file: %v", err)
	}
}

func TestTUIOpensImages(t *testing.T) {
	var opened []task.ImageFile
	StubViewer(t, func(files []task.ImageFile) error { opened = files; return nil })
	if err := tuiOptions(t).OpenImages([]task.ImageFile{{Name: "a.png"}}); err != nil || len(opened) != 1 {
		t.Errorf("opened %v, %v", opened, err)
	}
}
