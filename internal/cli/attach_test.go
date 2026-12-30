package cli_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// pngBytes is a small file, 3x2; another shade is another file.
func pngBytes(t *testing.T, shade uint8) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	m.Set(0, 0, color.NRGBA{R: shade, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// writeFile writes a file and returns its path.
func writeFile(t *testing.T, data []byte, parts ...string) string {
	t.Helper()
	path := filepath.Join(parts...)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func filesOf(t *testing.T, dir, ref string) []task.File {
	t.Helper()
	return resolveTask(t, boardOf(t, dir), ref).Files
}

// wantFiles checks the files of a task, written "<number> <name>".
func wantFiles(t *testing.T, dir, ref string, want ...string) {
	t.Helper()
	var got []string
	for _, im := range filesOf(t, dir, ref) {
		got = append(got, strings.TrimSpace(strconv.Itoa(im.Number)+" "+im.Name))
	}
	if !slices.Equal(got, want) {
		t.Errorf("images = %q, want %q", got, want)
	}
}

func wantHeadline(t *testing.T, out, want string) {
	t.Helper()
	if first, _, _ := strings.Cut(out, "\n"); first != want {
		t.Errorf("headline = %q, want %q", first, want)
	}
}

// wantRefused checks that a command fails with a message holding each of words
// and leaves the board alone.
func wantRefused(t *testing.T, dir string, args []string, words ...string) {
	t.Helper()
	before := boardTip(t, dir)
	out, errOut, code := run(t, dir, args...)
	if code == 0 {
		t.Errorf("%q succeeded:\n%s", args, out)
	}
	for _, w := range words {
		if !strings.Contains(errOut, w) {
			t.Errorf("%q: stderr %q lacks %q", args, errOut, w)
		}
	}
	if after := boardTip(t, dir); after != before {
		t.Errorf("%q wrote to the board", args)
	}
}

func TestAttachFile(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	shot := writeFile(t, pngBytes(t, 1), t.TempDir(), "shot.png")
	before := boardSubjects(t, dir)

	out := mustRun(t, dir, "attach", a, shot)
	wantHeadline(t, out, "Task "+a+" image 1 attached")
	if !strings.Contains(out, "A") || !strings.Contains(out, "<<<") {
		t.Errorf("the task is not shown in context:\n%s", out)
	}
	requireOneCommit(t, dir, before, "tasker: attach "+headerRef(t, dir, a))

	// A path is relative to the working directory; the name follows the format.
	writeFile(t, pngBytes(t, 2), dir, "other.jpg")
	wantHeadline(t, mustRun(t, dir, "attach", a, "other.jpg"), "Task "+a+" image 2 attached")
	wantFiles(t, dir, a, "1 shot.png", "2 other.png")

	if view := mustRun(t, dir, "view", a); !strings.Contains(view, "\nFiles:\n  1  shot.png   3x2  1 KB  ") {
		t.Errorf("view:\n%s", view)
	}
}

func TestAttachFlags(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	shot := writeFile(t, pngBytes(t, 1), files, "shot.png")
	fresh := writeFile(t, pngBytes(t, 2), files, "new.png")

	mustRun(t, dir, "attach", a, shot)
	first := filesOf(t, dir, a)[0]

	before := boardSubjects(t, dir)
	out := mustRun(t, dir, "attach", a, fresh, "--replace", "1")
	wantHeadline(t, out, "Task "+a+" image 1 replaced")
	requireOneCommit(t, dir, before, "tasker: attach "+headerRef(t, dir, a))
	wantFiles(t, dir, a, "1 shot.png")
	if filesOf(t, dir, a)[0].Hash == first.Hash {
		t.Error("the picture is still the old one")
	}

	mustRun(t, dir, "attach", a, shot, "--replace", "1", "--name", "x.png")
	wantFiles(t, dir, a, "1 x.png")
	mustRun(t, dir, "attach", a, shot, "--name", "login page")
	wantFiles(t, dir, a, "1 x.png", "2 login page.png")
}

func TestAttachOriginal(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	// Noise: with 256 colours it takes a third.
	random := rand.New(rand.NewSource(1))
	m := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for i := range 100 * 100 {
		m.Set(i%100, i/100, color.NRGBA{R: uint8(random.Int()), G: uint8(random.Int()), B: uint8(random.Int()), A: 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	shot := writeFile(t, buf.Bytes(), files, "shot.png")
	mustRun(t, dir, "attach", a, shot)
	mustRun(t, dir, "attach", a, shot, "--original")
	stored := filesOf(t, dir, a)
	if stored[0].Bytes >= buf.Len() || stored[1].Bytes != buf.Len() {
		t.Errorf("stored %d and %d bytes of %d; want fewer, then all", stored[0].Bytes, stored[1].Bytes, buf.Len())
	}
}

func TestAttachRefuses(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	shot := writeFile(t, pngBytes(t, 1), files, "shot.png")
	bulky := writeFile(t, bytes.Repeat([]byte("x"), 5<<20+1), files, "bulky.log")
	huge := writeFile(t, pngBytes(t, 1), files, "huge.png")
	if err := os.Truncate(huge, 50<<20+1); err != nil {
		t.Fatal(err)
	}

	wantRefused(t, dir, []string{"attach", "zz", shot}, "zz")
	wantRefused(t, dir, []string{"attach", a, filepath.Join(files, "none.png")}, "none.png")
	wantRefused(t, dir, []string{"attach", a, files}, files, "folder")
	if runtime.GOOS != "windows" { // which names its devices in its own way
		wantRefused(t, dir, []string{"attach", a, os.DevNull}, "not a regular file")
	}
	wantRefused(t, dir, []string{"attach", a, bulky}, "5.1 MB", "5 MB")
	wantRefused(t, dir, []string{"attach", a, huge}, "50.1 MB", "50 MB")
	wantRefused(t, dir, []string{"attach", a, shot, "--name", ".."}, `".."`)
	wantRefused(t, dir, []string{"attach", a, shot, "--replace", "1"}, "has no file 1")
	wantRefused(t, dir, []string{"attach", a, shot, "--replace", "0"}, "has no file 0")
}

func TestAttachAnyFile(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	mustRun(t, dir, "attach", a, writeFile(t, []byte("some text"), files, "text.png"))
	mustRun(t, dir, "attach", a, writeFile(t, bytes.Repeat([]byte("x"), 5<<20), files, "Makefile"))
	got := filesOf(t, dir, a)
	if len(got) != 2 || got[0].Format != "" || got[0].Name != "text.png" || got[1].Name != "Makefile" || got[1].Bytes != 5<<20 {
		t.Errorf("stored %+v", got)
	}
}

// Serial: it swaps the clipboard.
func TestAttachClipboard(t *testing.T) {
	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")

	cli.StubClipboard(t, func() ([]byte, error) { return pngBytes(t, 1), nil })
	wantHeadline(t, mustRun(t, dir, "attach", a), "Task "+a+" image 1 attached")
	mustRun(t, dir, "attach", a, "--name", "shot")
	wantFiles(t, dir, a, "1", "2 shot.png")

	cli.StubClipboard(t, func() ([]byte, error) { return nil, desktop.ErrNoImage })
	wantRefused(t, dir, []string{"attach", a}, "tasker: the clipboard holds no image")

	cli.StubClipboard(t, func() ([]byte, error) { return nil, errors.New("must not be read") })
	wantRefused(t, dir, []string{"attach", "zz"}, "zz")
	wantRefused(t, dir, []string{"attach", a, "--replace", "7"}, "has no file 7")
}

func TestAttachHelp(t *testing.T) {
	t.Parallel()
	out := mustRun(t, t.TempDir(), "attach", "--help")
	for _, want := range []string{"SSH", "public"} {
		if !strings.Contains(out, want) {
			t.Errorf("the help lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "deleted") {
		t.Errorf("the help says that images are deleted:\n%s", out)
	}
}
