package cli_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// withFiles is a repository with a task that holds a file for each name, by
// what is stored on the board: a name is not made safe here.
func withFiles(t *testing.T, names ...string) (dir, ref string) {
	t.Helper()
	dir = testrepo.New(t)
	ref = refOf(t, mustRun(t, dir, "new", "A"), "created")
	if len(names) == 0 {
		return dir, ref
	}
	var files []attachment.Prepared
	for i, name := range names {
		files = append(files, attachment.Prepared{
			Data: pngBytes(t, uint8(i+1)), Format: picture.PNG, Width: 3, Height: 2, Name: name,
		})
	}
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AttachFiles(ref, files); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	return dir, ref
}

// loseFile deletes the data of a file here, as if it was never fetched.
func loseFile(t *testing.T, dir, ref string, number int) {
	t.Helper()
	im, ok := resolveTask(t, boardOf(t, dir), ref).FileNumbered(number)
	if !ok {
		t.Fatalf("no file %d", number)
	}
	cmd := exec.Command("git", "update-ref", "-d", "refs/tasker/files/"+im.Hash)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// wantSavedFiles checks the names in a folder.
func wantSavedFiles(t *testing.T, folder string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Error(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s holds %q, want %q", folder, got, want)
	}
}

func TestFilesList(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "shot.png", "", "b\x1b[31m.png")
	loseFile(t, dir, a, 2)
	lines := strings.Split(mustRun(t, dir, "files", a), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "1  shot.png   3x2  1 KB  ") ||
		lines[1] != "2             not on this machine; tasker sync gets it if the remote still has it" ||
		!strings.HasPrefix(lines[2], "3  b[31m.png  3x2") {
		t.Errorf("files:\n%q", lines)
	}
	if out := mustRun(t, dir, "--color=always", "files", a, "3"); !strings.HasPrefix(out, "\x1b[34m3\x1b[0m  ") {
		t.Errorf("the number is not coloured: %q", out)
	}
	if out := mustRun(t, dir, "files", a, "3", "1"); strings.Count(out, "\n") != 2 || !strings.HasPrefix(out, "3  ") {
		t.Errorf("files 3 1:\n%s", out)
	}
	wantRefused(t, dir, []string{"files", a, "4"}, "has no file 4")
	wantRefused(t, dir, []string{"files", a, "99999999999999999999"}, "99999999999999999999")
	wantRefused(t, dir, []string{"files", a, "shot.png"}, `"shot.png"`)

	dir, a = withFiles(t)
	if out := mustRun(t, dir, "files", a); out != "No files to show.\n" {
		t.Errorf("without files: %q", out)
	}
	wantRefused(t, dir, []string{"files", a, "--save"}, "has no files")
	wantRefused(t, dir, []string{"files", a, "--open"}, "has no files")
}

func TestFilesSave(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "shot.png", "shot.png", "")
	id := resolveTask(t, boardOf(t, dir), a).ID
	unnamed := a + "-" + id[:7] + "-3.png"

	// The spec's examples.
	out := mustRun(t, dir, "files", a, "--save")
	all := []string{"shot-2.png", "shot.png", unnamed}
	slices.Sort(all)
	for _, name := range all {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Error(err)
		}
		if !strings.Contains(out, " saved to "+name+"\n") {
			t.Errorf("output lacks %s:\n%s", name, out)
		}
	}
	tmp := t.TempDir()
	mustRun(t, dir, "files", a, "2", "--save", tmp)
	wantSavedFiles(t, tmp, "shot.png")
	mustRun(t, dir, "files", a, "2", "--save", filepath.Join(tmp, "other.png"))
	wantSavedFiles(t, tmp, "other.png", "shot.png")
	if got, err := os.ReadFile(filepath.Join(tmp, "other.png")); err != nil || string(got) != string(pngBytes(t, 2)) {
		t.Errorf("other.png is not file 2: %v", err)
	}

	for name, args := range map[string][]string{
		"value":           {"--save=DIR"},
		"path first":      {"--save", "DIR", "2"},
		"number between":  {"2", "DIR", "--save"},
		"path before all": {"DIR", "2", "--save"},
	} {
		tmp := t.TempDir()
		for i := range args {
			args[i] = strings.Replace(args[i], "DIR", tmp, 1)
		}
		mustRun(t, dir, append([]string{"files", a}, args...)...)
		if name == "value" {
			wantSavedFiles(t, tmp, all...)
		} else {
			wantSavedFiles(t, tmp, "shot.png")
		}
	}

	// A folder with a slash at the end is made; one without is a file name.
	tmp = t.TempDir()
	mustRun(t, dir, "files", a, "--save", tmp+"/new/sub/")
	wantSavedFiles(t, filepath.Join(tmp, "new", "sub"), all...)
	wantRefused(t, dir, []string{"files", a, "--save", filepath.Join(tmp, "x.png")}, "x.png", "slash")
	wantRefused(t, dir, []string{"files", a, "1", "--save", tmp, "other"}, "other")
	wantRefused(t, dir, []string{"files", a, "1", "--save=" + tmp, "other"}, "other")
	wantRefused(t, dir, []string{"files", a, "--force"}, "--save")
	wantSavedFiles(t, tmp, "new")
}

func TestFilesSaveRefusesToOverwrite(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "a.png", "b.png")
	tmp := t.TempDir()
	b := writeFile(t, []byte("mine"), tmp, "b.png")
	wantRefused(t, dir, []string{"files", a, "--save", tmp}, b, "--force")
	wantRefused(t, dir, []string{"files", a, "1", "--save", b}, b, "--force")
	wantSavedFiles(t, tmp, "b.png")
	if got, _ := os.ReadFile(b); string(got) != "mine" {
		t.Errorf("b.png now holds %q", got)
	}

	mustRun(t, dir, "files", a, "--save", tmp, "--force")
	wantSavedFiles(t, tmp, "a.png", "b.png")
	if got, _ := os.ReadFile(b); string(got) != string(pngBytes(t, 2)) {
		t.Error("--force did not overwrite b.png")
	}

	// A folder is never replaced, and is found before anything is written.
	tmp = t.TempDir()
	if err := os.Mkdir(filepath.Join(tmp, "b.png"), 0o700); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, dir, []string{"files", a, "--save", tmp, "--force"}, "b.png")
	wantSavedFiles(t, tmp, "b.png")
}

// symlink makes a link, or skips the test where the system does not let it.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
}

// wantRegular checks that path is a file of its own, not a link, with data.
func wantRegular(t *testing.T, path string, data []byte) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Error(err)
		return
	}
	if !info.Mode().IsRegular() {
		t.Errorf("%s is %v, want a regular file", path, info.Mode())
	}
	if got, _ := os.ReadFile(path); string(got) != string(data) {
		t.Errorf("%s does not hold the file", path)
	}
}

// A repository may carry a link with the name of a file: --force replaces the
// link and leaves alone what it points at.
func TestFilesSaveReplacesALink(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "a.png", "b.png", "c.png")
	out, outside := t.TempDir(), t.TempDir()
	victim := writeFile(t, []byte("mine"), outside, "victim")
	symlink(t, victim, filepath.Join(out, "a.png"))
	symlink(t, filepath.Join(outside, "none"), filepath.Join(out, "b.png")) // dangling

	wantRefused(t, dir, []string{"files", a, "1", "--save", out}, "a.png", "--force")
	wantRefused(t, dir, []string{"files", a, "2", "--save", out}, "b.png", "--force")
	wantSavedFiles(t, outside, "victim")

	mustRun(t, dir, "files", a, "--save", out, "--force")
	wantSavedFiles(t, out, "a.png", "b.png", "c.png")
	wantRegular(t, filepath.Join(out, "a.png"), pngBytes(t, 1))
	wantRegular(t, filepath.Join(out, "b.png"), pngBytes(t, 2))
	wantSavedFiles(t, outside, "victim")
	if got, _ := os.ReadFile(victim); string(got) != "mine" {
		t.Errorf("the file outside now holds %q", got)
	}

	// The permissions are those of a file saved anew.
	fresh := t.TempDir()
	mustRun(t, dir, "files", a, "1", "--save", fresh)
	want, err := os.Stat(filepath.Join(fresh, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(filepath.Join(out, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode() != want.Mode() {
		t.Errorf("an overwritten file is %v, want %v", got.Mode(), want.Mode())
	}

	// The folder typed may be a link: that is the user's choice.
	link := filepath.Join(t.TempDir(), "link")
	symlink(t, fresh, link)
	mustRun(t, dir, "files", a, "2", "--save", link)
	mustRun(t, dir, "files", a, "1", "--save", link+"/", "--force")
	wantSavedFiles(t, fresh, "a.png", "b.png")
}

// What cannot be replaced is found before anything is written.
func TestFilesSaveRefusesALinkToNoFile(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "a.png", "b.png")
	targets := map[string]string{t.TempDir(): "is a folder"}
	if runtime.GOOS != "windows" {
		targets[os.DevNull] = "is not a regular file"
	}
	for target, reason := range targets {
		out := t.TempDir()
		symlink(t, target, filepath.Join(out, "b.png"))
		wantRefused(t, dir, []string{"files", a, "--save", out, "--force"}, "b.png "+reason, "nothing was saved")
		wantRefused(t, dir, []string{"files", a, "--save", out}, "b.png")
		wantSavedFiles(t, out, "b.png")
	}
}

func TestFilesSaveStaysInTheFolder(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "../../evil.png", `..\..\evil.exe`)
	tmp := filepath.Join(t.TempDir(), "x", "y")
	mustRun(t, dir, "files", a, "--save", tmp+"/")
	wantSavedFiles(t, tmp, "evil.exe.png", "evil.png")
}

func TestFilesMissing(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "a.png", "b\x1b.png")
	loseFile(t, dir, a, 2)
	tmp := t.TempDir()
	const reason = "file 2 b.png: not on this machine; tasker sync gets it if the remote still has it"
	wantRefused(t, dir, []string{"files", a, "--save", tmp}, reason)
	wantSavedFiles(t, tmp, "a.png")

	// Nothing to save: the folder is not made either.
	wantRefused(t, dir, []string{"files", a, "2", "--save", tmp + "/new/"}, reason)
	// Told beside another failure too.
	wantRefused(t, dir, []string{"files", a, "--save", tmp}, reason, "--force")
	wantSavedFiles(t, tmp, "a.png")
}

// Serial: it swaps the viewer.
func TestFilesOpen(t *testing.T) {
	dir, a := withFiles(t, "a.png", "b.png")
	var opened []int
	var fail error
	cli.StubViewer(t, func(files []task.FileContent) error {
		opened = nil
		for _, f := range files {
			opened = append(opened, f.File.Number)
		}
		return fail
	})
	mustRun(t, dir, "files", a, "--open")
	if !slices.Equal(opened, []int{1, 2}) {
		t.Errorf("opened %v, want all", opened)
	}
	mustRun(t, dir, "files", a, "2", "--open")
	if !slices.Equal(opened, []int{2}) {
		t.Errorf("opened %v, want 2", opened)
	}
	wantRefused(t, dir, []string{"files", a, "--open", "some/path"}, `"some/path"`)

	loseFile(t, dir, a, 1)
	wantRefused(t, dir, []string{"files", a, "--open"}, "file 1 a.png: not on this machine")
	if !slices.Equal(opened, []int{2}) {
		t.Errorf("opened %v, want the one that is here", opened)
	}
	opened = nil
	wantRefused(t, dir, []string{"files", a, "1", "--open"}, "file 1 a.png: not on this machine")
	if opened != nil {
		t.Errorf("the viewer was started for %v", opened)
	}
	fail = errors.New("tasker: no viewer")
	wantRefused(t, dir, []string{"files", a, "2", "--open"}, "tasker: no viewer")
}

// Serial: it swaps the viewer.
func TestFilesOpenImagesOnly(t *testing.T) {
	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	files := t.TempDir()
	mustRun(t, dir, "attach", a, writeFile(t, pngBytes(t, 1), files, "shot.png"), writeFile(t, []byte("boom\n"), files, "crash.log"))
	// The record says image over the content of a script.
	board, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = board.AttachFiles(a, []attachment.Prepared{{Data: []byte("#!/bin/sh\n"), Format: picture.PNG, Width: 3, Height: 2, Name: "fake.png"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := board.Close(); err != nil {
		t.Fatal(err)
	}

	var opened []int
	var calls int
	cli.StubViewer(t, func(files []task.FileContent) error {
		calls++
		opened = nil
		for _, f := range files {
			opened = append(opened, f.File.Number)
		}
		return nil
	})
	wantRefused(t, dir, []string{"files", a, "--open"},
		"file 2 crash.log: not an image; use --save", "file 3 fake.png: not an image; use --save")
	if !slices.Equal(opened, []int{1}) {
		t.Errorf("opened %v, want the picture alone", opened)
	}

	calls = 0
	wantRefused(t, dir, []string{"files", a, "2", "3", "--open"}, "file 2 crash.log: not an image")
	if calls != 0 {
		t.Error("the viewer was started with no image to open")
	}
}

func TestFilesSaveMode(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("no execute bits")
	}

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	files, out := t.TempDir(), t.TempDir()
	script := writeFile(t, []byte("#!/bin/sh\n"), files, "run.sh")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	mustRun(t, dir, "attach", a, script)

	mode := func() os.FileMode {
		t.Helper()
		info, err := os.Stat(filepath.Join(out, "run.sh"))
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode()
	}
	mustRun(t, dir, "files", a, "--save", out)
	if mode()&0o111 != 0 {
		t.Errorf("saved with mode %v", mode())
	}
	if err := os.Chmod(filepath.Join(out, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustRun(t, dir, "files", a, "--save", out, "--force")
	if mode()&0o111 != 0 {
		t.Errorf("saved over an executable with mode %v", mode())
	}
}

func TestFilesRemoveNeedsANumber(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "a.png", "b.png", "c.png")
	wantRefused(t, dir, []string{"files", a, "--remove"}, "number")
	wantRefused(t, dir, []string{"files", a, "--remove", "1", "4"}, "has no file 4")

	before := boardSubjects(t, dir)
	out := mustRun(t, dir, "files", a, "--remove", "2")
	wantHeadline(t, out, "Task "+a+" file 2 removed")
	requireOneCommit(t, dir, before, "tasker: remove file "+headerRef(t, dir, a))
	wantFiles(t, dir, a, "1 a.png", "3 c.png")

	wantHeadline(t, mustRun(t, dir, "files", a, "3", "1", "3", "--remove"), "Task "+a+" files 3, 1 removed")
	wantFiles(t, dir, a)
}

func TestFilesRename(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "a.png", "b.png")
	wantRefused(t, dir, []string{"files", a, "--rename", "x"}, "one file")
	wantRefused(t, dir, []string{"files", a, "1", "2", "--rename", "x"}, "one file")
	wantRefused(t, dir, []string{"files", a, "1", "--rename", ".."}, `".."`)
	wantRefused(t, dir, []string{"files", a, "3", "--rename", "x"}, "has no file 3")

	before := boardSubjects(t, dir)
	wantHeadline(t, mustRun(t, dir, "files", a, "1", "--rename", "x"), "Task "+a+" file 1 renamed")
	requireOneCommit(t, dir, before, "tasker: rename file "+headerRef(t, dir, a))
	wantFiles(t, dir, a, "1 x.png", "2 b.png")

	before = boardSubjects(t, dir)
	wantHeadline(t, mustRun(t, dir, "files", a, "1", "--rename", "x.png"), "Task "+a+" file 1 already has that name")
	if after := boardSubjects(t, dir); len(after) != len(before) {
		t.Errorf("a rename to the same name wrote %q", after[0])
	}
}

func TestFilesOneActionAtATime(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "a.png")
	actions := [][]string{{"--save"}, {"--open"}, {"--rename", "x"}, {"--remove"}}
	for i, one := range actions {
		for _, other := range actions[i+1:] {
			args := append([]string{"files", a, "1"}, append(slices.Clone(one), other...)...)
			wantRefused(t, dir, args, one[0][2:], other[0][2:])
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a.png")); err == nil {
		t.Error("a refused command saved the file")
	}
}

// --save takes no value after a space, so in this order the path is read as the
// task.
func TestFilesSaveBeforeTheTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "Task"), "created")
	wantRefused(t, dir, []string{"files", "--save", "out/", a}, `no task matching "out/"`, "tasker files "+a+" --save out/")
	_, errOut, _ := run(t, dir, "files", "--save", "out/", "zz9")
	if want := "tasker: no task matching \"out/\"\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
}

// No shell expands the ~ of --save='~/x' or of --save=~/x. Serial: it sets the
// environment.
func TestFilesSaveInTheHomeFolder(t *testing.T) {
	dir, a := withFiles(t, "a.png")
	home := t.TempDir()
	t.Setenv("HOME", home)
	mustRun(t, dir, "files", a, "--save=~/new/")
	wantSavedFiles(t, filepath.Join(home, "new"), "a.png")
	mustRun(t, dir, "files", a, "--save", "~/b.png")
	mustRun(t, dir, "files", a, "--save=~")
	wantSavedFiles(t, home, "a.png", "b.png", "new")
	// Another user's home is not looked for, and ./~ is a folder of that name.
	mustRun(t, dir, "files", a, "--save=~b/")
	wantSavedFiles(t, filepath.Join(dir, "~b"), "a.png")
	mustRun(t, dir, "files", a, "--save=./~/")
	wantSavedFiles(t, filepath.Join(dir, "~"), "a.png")
}
