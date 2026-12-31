package cli_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"os/exec"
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
		t.Errorf("files = %q, want %q", got, want)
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
	wantHeadline(t, out, "Task "+a+" file 1 attached")
	if !strings.Contains(out, "A") || !strings.Contains(out, "<<<") {
		t.Errorf("the task is not shown in context:\n%s", out)
	}
	requireOneCommit(t, dir, before, "tasker: attach "+headerRef(t, dir, a))

	// A path is relative to the working directory; the name follows the format.
	writeFile(t, pngBytes(t, 2), dir, "other.jpg")
	wantHeadline(t, mustRun(t, dir, "attach", a, "other.jpg"), "Task "+a+" file 2 attached")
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
	wantHeadline(t, out, "Task "+a+" file 1 replaced")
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
	// Before the file is looked at.
	wantRefused(t, dir, []string{"attach", a, filepath.Join(dir, "gone.png"), "--name", ".."}, `".."`)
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

func TestAttachClipboard(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	attach := func(c desktop.Content, err error, args ...string) (out, errOut string, code int) {
		var stdout, stderr bytes.Buffer
		code = cli.RunWithClipboard(append([]string{"attach", a}, args...), &stdout, &stderr, dir, c, err)
		return stdout.String(), stderr.String(), code
	}
	attached := func(headline string, c desktop.Content, args ...string) {
		t.Helper()
		out, errOut, code := attach(c, nil, args...)
		if code != 0 {
			t.Fatalf("attach %q: %s", args, errOut)
		}
		wantHeadline(t, out, "Task "+a+" "+headline)
	}
	refused := func(want string, c desktop.Content, err error, args ...string) {
		t.Helper()
		before := boardTip(t, dir)
		if _, errOut, code := attach(c, err, args...); code == 0 || !strings.Contains(errOut, want) {
			t.Errorf("attach %q: exit %d, stderr %q lacks %q", args, code, errOut, want)
		}
		if boardTip(t, dir) != before {
			t.Errorf("attach %q wrote to the board", args)
		}
	}

	shot := desktop.Content{Image: pngBytes(t, 1)}
	attached("file 1 attached", shot)
	attached("file 2 attached", shot, "--name", "shot")
	wantFiles(t, dir, a, "1", "2 shot.png")

	log := writeFile(t, []byte("log"), files, "crash.log")
	picture := writeFile(t, pngBytes(t, 2), files, "a b.png")
	one, two := desktop.Content{Files: []string{log}}, desktop.Content{Files: []string{log, picture}}
	attached("files 3, 4 attached", two)
	attached("file 1 replaced", one, "--replace", "1", "--name", "x.log")
	wantFiles(t, dir, a, "1 x.log", "2 shot.png", "3 crash.log", "4 a b.png")

	refused("--name goes with one file", two, nil, "--name", "x")
	refused("--replace goes with one file", two, nil, "--replace", "1")
	refused(filepath.Base(files)+" is a folder", desktop.Content{Files: []string{log, files}}, nil)
	refused("tasker: the clipboard holds no file and no image", desktop.Content{}, desktop.ErrNothing)
	refused("tasker: the clipboard holds text, not a file or an image", desktop.Content{}, desktop.ErrText)
	refused("has no file 7", desktop.Content{}, errors.New("must not be read"), "--replace", "7")
}

func TestAttachHelp(t *testing.T) {
	t.Parallel()
	out := mustRun(t, t.TempDir(), "attach", "--help")
	for _, want := range []string{"copied in a file manager", "SSH", "public", "256 colours", "1 MB", "5 MB", "tasker cleanup --unused", "copies"} {
		if !strings.Contains(out, want) {
			t.Errorf("the help lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "deleted") {
		t.Errorf("the help says that images are deleted:\n%s", out)
	}
}

func TestAttachSeveral(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	spec := writeFile(t, []byte("# spec"), files, "spec.md")
	shot := writeFile(t, pngBytes(t, 1), files, "shot.png")
	mk := writeFile(t, []byte("all:\n"), files, "Makefile")

	before := boardSubjects(t, dir)
	out := mustRun(t, dir, "attach", a, spec, shot, mk)
	wantHeadline(t, out, "Task "+a+" files 1, 2, 3 attached")
	requireOneCommit(t, dir, before, "tasker: attach "+headerRef(t, dir, a))
	wantFiles(t, dir, a, "1 spec.md", "2 shot.png", "3 Makefile")

	// All or none: a second file that cannot be had leaves the ticket and the refs as they were.
	bulky := writeFile(t, bytes.Repeat([]byte("x"), 5<<20+1), files, "bulky.log")
	fresh := writeFile(t, []byte("new data"), files, "fresh.txt")
	refs := fileRefs(t, dir)
	for _, bad := range []struct{ path, word string }{
		{filepath.Join(files, "none.txt"), "none.txt"},
		{bulky, "bulky.log"},
		{files, "folder"},
	} {
		wantRefused(t, dir, []string{"attach", a, fresh, bad.path}, bad.word)
		wantFiles(t, dir, a, "1 spec.md", "2 shot.png", "3 Makefile")
		if got := fileRefs(t, dir); got != refs {
			t.Errorf("a refused attach left refs:\n%s\nwas:\n%s", got, refs)
		}
	}
}

// fileRefs lists the refs that hold files.
func fileRefs(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "for-each-ref", "refs/tasker/files/")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestAttachOneFileFlags(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	one := writeFile(t, []byte("one"), files, "one.txt")
	two := writeFile(t, []byte("two"), files, "two.txt")
	mustRun(t, dir, "attach", a, one)
	wantRefused(t, dir, []string{"attach", a, one, two, "--name", "x"}, "tasker: --name goes with one file")
	wantRefused(t, dir, []string{"attach", a, one, two, "--replace", "1"}, "tasker: --replace goes with one file")
}

func TestReplaceWithItself(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	spec := writeFile(t, []byte("# spec"), files, "spec.md")
	mustRun(t, dir, "attach", a, spec)

	tip := boardTip(t, dir)
	out := mustRun(t, dir, "attach", a, spec, "--replace", "1")
	wantHeadline(t, out, "Task "+a+" file 1 is already that")
	mustRun(t, dir, "attach", a, spec, "--replace", "1", "--name", "spec.md")
	if got := boardTip(t, dir); got != tip {
		t.Error("replacing a file by itself wrote to the board")
	}

	out = mustRun(t, dir, "attach", a, spec, "--replace", "1", "--name", "plan.md")
	wantHeadline(t, out, "Task "+a+" file 1 renamed")
	wantFiles(t, dir, a, "1 plan.md")

	// The data is not here: it is stored, and the board stays.
	loseFile(t, dir, a, 1)
	tip = boardTip(t, dir)
	mustRun(t, dir, "attach", a, spec, "--replace", "1")
	if got := boardTip(t, dir); got != tip {
		t.Error("storing the data again wrote to the board")
	}
	if out := mustRun(t, dir, "files", a); strings.Contains(out, "not on this machine") {
		t.Errorf("the data is still not here:\n%s", out)
	}
}

func TestAttachUpdate(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	mustRun(t, dir, "attach", a, writeFile(t, []byte("log"), files, "other.log"))
	spec := writeFile(t, []byte("one"), files, "spec.md")

	wantHeadline(t, mustRun(t, dir, "attach", a, spec, "--update"), "Task "+a+" file 2 attached")

	before := boardSubjects(t, dir)
	if out := mustRun(t, dir, "attach", a, spec, "--update"); !strings.Contains(out, "file 2 is already that") {
		t.Errorf("the same content: %s", out)
	}
	if after := boardSubjects(t, dir); !slices.Equal(after, before) {
		t.Errorf("the same content wrote to the board: %q", after)
	}

	writeFile(t, []byte("two"), files, "spec.md")
	wantHeadline(t, mustRun(t, dir, "attach", a, spec, "--update"), "Task "+a+" file 2 replaced")
	requireOneCommit(t, dir, before, "tasker: attach "+headerRef(t, dir, a))
	wantFiles(t, dir, a, "1 other.log", "2 spec.md")

	mustRun(t, dir, "attach", a, spec, "--update", "--name", "other.log")
	wantFiles(t, dir, a, "1 other.log", "2 spec.md")
	if got := filesOf(t, dir, a); got[0].Hash != got[1].Hash {
		t.Error("--name did not choose the file to replace")
	}
}

// The name that counts is the one stored: cleaned, with the image's ending.
func TestAttachUpdateStoredName(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	var flat bytes.Buffer // which takes less as a PNG
	if err := jpeg.Encode(&flat, image.NewGray(image.Rect(0, 0, 200, 200)), nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		writeFile(t, []byte("A=1"), files, ".env.example"),
		writeFile(t, flat.Bytes(), files, "shot.jpg"),
	} {
		mustRun(t, dir, "attach", a, path, "--update")
		mustRun(t, dir, "attach", a, path, "--update")
	}
	wantFiles(t, dir, a, "1 env.example", "2 shot.png")
}

func TestAttachUpdateRefuses(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	doc := writeFile(t, []byte("one"), files, "a.md")
	mustRun(t, dir, "attach", a, doc)
	mustRun(t, dir, "attach", a, doc)

	wantRefused(t, dir, []string{"attach", a, doc, "--update"}, "a.md", "1, 2", "--replace")
	wantRefused(t, dir, []string{"attach", a, "--update"}, "--update needs a file")
	wantRefused(t, dir, []string{"attach", a, doc, doc, "--update"}, "--update goes with one file")
	wantRefused(t, dir, []string{"attach", a, doc, "--update", "--replace", "1"}, "--update and --replace do not go together")
}

func TestAttachUpdateRenamed(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	doc := writeFile(t, []byte("one"), files, "a.md")
	mustRun(t, dir, "attach", a, doc)
	mustRun(t, dir, "files", a, "1", "--rename", "b.md")
	mustRun(t, dir, "attach", a, doc, "--update")
	wantFiles(t, dir, a, "1 b.md", "2 a.md")
}

func TestAttachUpdateClosed(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	doc := writeFile(t, []byte("one"), files, "a.md")
	mustRun(t, dir, "attach", a, doc)
	mustRun(t, dir, "done", a)
	ref := resolveTask(t, boardOf(t, dir), a).ID
	writeFile(t, []byte("two"), files, "a.md")
	if out := mustRun(t, dir, "attach", ref, doc, "--update"); !strings.Contains(out, "file 1 replaced") {
		t.Errorf("a closed task: %s", out)
	}
	if out := mustRun(t, dir, "view", ref); !strings.Contains(out, "[x]") {
		t.Errorf("the task was reopened:\n%s", out)
	}
}

// A file that was cleaned up comes back, though its content is the same.
func TestAttachUpdateCleaned(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	doc := writeFile(t, []byte("one"), files, "a.md")
	mustRun(t, dir, "attach", a, doc)
	mustRun(t, dir, "cleanup", filesOf(t, dir, a)[0].Hash, "--yes")

	wantHeadline(t, mustRun(t, dir, "attach", a, doc, "--update"), "Task "+a+" file 1 replaced")
	saved := filepath.Join(files, "back.md")
	mustRun(t, dir, "files", a, "1", "--save", saved)
	wantRegular(t, saved, []byte("one"))
}

// A file without a name on the ticket, such as a pasted picture, is not the
// earlier copy of a file whose own name cleans to nothing.
func TestAttachUpdateNameless(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	doc := writeFile(t, []byte("one"), files, "\u200b")
	mustRun(t, dir, "attach", a, doc)

	wantRefused(t, dir, []string{"attach", a, doc, "--update"}, "--update needs a name", "--name")
	mustRun(t, dir, "attach", a, doc, "--update", "--name", "b.md")
}
