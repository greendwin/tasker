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
	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// withImages is a repository with a task that holds an image for each name, by
// what is stored on the board: a name is not made safe here.
func withImages(t *testing.T, names ...string) (dir, ref string) {
	t.Helper()
	dir = testrepo.New(t)
	ref = refOf(t, mustRun(t, dir, "new", "A"), "created")
	if len(names) == 0 {
		return dir, ref
	}
	var images []picture.Prepared
	for i, name := range names {
		images = append(images, picture.Prepared{
			Data: pngBytes(t, uint8(i+1)), Format: picture.PNG, Width: 3, Height: 2, Name: name,
		})
	}
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AttachImages(ref, images); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	return dir, ref
}

// loseImage deletes the data of an image here, as if it was never fetched.
func loseImage(t *testing.T, dir, ref string, number int) {
	t.Helper()
	im, ok := resolveTask(t, boardOf(t, dir), ref).ImageNumbered(number)
	if !ok {
		t.Fatalf("no image %d", number)
	}
	cmd := exec.Command("git", "update-ref", "-d", "refs/tasker/images/"+im.Hash)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// wantFiles checks the names in a folder.
func wantFiles(t *testing.T, folder string, want ...string) {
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

func TestImagesList(t *testing.T) {
	t.Parallel()

	dir, a := withImages(t, "shot.png", "", "b\x1b[31m.png")
	loseImage(t, dir, a, 2)
	lines := strings.Split(mustRun(t, dir, "images", a), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "1  shot.png   3x2  1 KB  ") ||
		lines[1] != "2             not on this machine; tasker sync gets it if the remote still has it" ||
		!strings.HasPrefix(lines[2], "3  b[31m.png  3x2") {
		t.Errorf("images:\n%q", lines)
	}
	if out := mustRun(t, dir, "images", a, "3", "1"); strings.Count(out, "\n") != 2 || !strings.HasPrefix(out, "3  ") {
		t.Errorf("images 3 1:\n%s", out)
	}
	wantRefused(t, dir, []string{"images", a, "4"}, "has no image 4")
	wantRefused(t, dir, []string{"images", a, "99999999999999999999"}, "99999999999999999999")
	wantRefused(t, dir, []string{"images", a, "shot.png"}, `"shot.png"`)

	dir, a = withImages(t)
	if out := mustRun(t, dir, "images", a); out != "No images to show.\n" {
		t.Errorf("without images: %q", out)
	}
	wantRefused(t, dir, []string{"images", a, "--save"}, "has no images")
	wantRefused(t, dir, []string{"images", a, "--open"}, "has no images")
}

func TestImagesSave(t *testing.T) {
	t.Parallel()

	dir, a := withImages(t, "shot.png", "shot.png", "")
	id := resolveTask(t, boardOf(t, dir), a).ID
	unnamed := a + "-" + id[:7] + "-3.png"

	// The spec's examples.
	out := mustRun(t, dir, "images", a, "--save")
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
	mustRun(t, dir, "images", a, "2", "--save", tmp)
	wantFiles(t, tmp, "shot.png")
	mustRun(t, dir, "images", a, "2", "--save", filepath.Join(tmp, "other.png"))
	wantFiles(t, tmp, "other.png", "shot.png")
	if got, err := os.ReadFile(filepath.Join(tmp, "other.png")); err != nil || string(got) != string(pngBytes(t, 2)) {
		t.Errorf("other.png is not image 2: %v", err)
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
		mustRun(t, dir, append([]string{"images", a}, args...)...)
		if name == "value" {
			wantFiles(t, tmp, all...)
		} else {
			wantFiles(t, tmp, "shot.png")
		}
	}

	// A folder with a slash at the end is made; one without is a file name.
	tmp = t.TempDir()
	mustRun(t, dir, "images", a, "--save", tmp+"/new/sub/")
	wantFiles(t, filepath.Join(tmp, "new", "sub"), all...)
	wantRefused(t, dir, []string{"images", a, "--save", filepath.Join(tmp, "x.png")}, "x.png", "slash")
	wantRefused(t, dir, []string{"images", a, "1", "--save", tmp, "other"}, "other")
	wantRefused(t, dir, []string{"images", a, "1", "--save=" + tmp, "other"}, "other")
	wantRefused(t, dir, []string{"images", a, "--force"}, "--save")
	wantFiles(t, tmp, "new")
}

func TestImagesSaveRefusesToOverwrite(t *testing.T) {
	t.Parallel()

	dir, a := withImages(t, "a.png", "b.png")
	tmp := t.TempDir()
	b := writeFile(t, []byte("mine"), tmp, "b.png")
	wantRefused(t, dir, []string{"images", a, "--save", tmp}, b, "--force")
	wantRefused(t, dir, []string{"images", a, "1", "--save", b}, b, "--force")
	wantFiles(t, tmp, "b.png")
	if got, _ := os.ReadFile(b); string(got) != "mine" {
		t.Errorf("b.png now holds %q", got)
	}

	mustRun(t, dir, "images", a, "--save", tmp, "--force")
	wantFiles(t, tmp, "a.png", "b.png")
	if got, _ := os.ReadFile(b); string(got) != string(pngBytes(t, 2)) {
		t.Error("--force did not overwrite b.png")
	}

	// A folder is never replaced, and is found before anything is written.
	tmp = t.TempDir()
	if err := os.Mkdir(filepath.Join(tmp, "b.png"), 0o700); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, dir, []string{"images", a, "--save", tmp, "--force"}, "b.png")
	wantFiles(t, tmp, "b.png")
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
		t.Errorf("%s does not hold the image", path)
	}
}

// A repository may carry a link with the name of an image: --force replaces the
// link and leaves alone what it points at.
func TestImagesSaveReplacesALink(t *testing.T) {
	t.Parallel()

	dir, a := withImages(t, "a.png", "b.png", "c.png")
	out, outside := t.TempDir(), t.TempDir()
	victim := writeFile(t, []byte("mine"), outside, "victim")
	symlink(t, victim, filepath.Join(out, "a.png"))
	symlink(t, filepath.Join(outside, "none"), filepath.Join(out, "b.png")) // dangling

	wantRefused(t, dir, []string{"images", a, "1", "--save", out}, "a.png", "--force")
	wantRefused(t, dir, []string{"images", a, "2", "--save", out}, "b.png", "--force")
	wantFiles(t, outside, "victim")

	mustRun(t, dir, "images", a, "--save", out, "--force")
	wantFiles(t, out, "a.png", "b.png", "c.png")
	wantRegular(t, filepath.Join(out, "a.png"), pngBytes(t, 1))
	wantRegular(t, filepath.Join(out, "b.png"), pngBytes(t, 2))
	wantFiles(t, outside, "victim")
	if got, _ := os.ReadFile(victim); string(got) != "mine" {
		t.Errorf("the file outside now holds %q", got)
	}

	// The permissions are those of a file saved anew.
	fresh := t.TempDir()
	mustRun(t, dir, "images", a, "1", "--save", fresh)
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
	mustRun(t, dir, "images", a, "2", "--save", link)
	mustRun(t, dir, "images", a, "1", "--save", link+"/", "--force")
	wantFiles(t, fresh, "a.png", "b.png")
}

// What cannot be replaced is found before anything is written.
func TestImagesSaveRefusesALinkToNoFile(t *testing.T) {
	t.Parallel()

	dir, a := withImages(t, "a.png", "b.png")
	targets := map[string]string{t.TempDir(): "is a folder"}
	if runtime.GOOS != "windows" {
		targets[os.DevNull] = "is not a regular file"
	}
	for target, reason := range targets {
		out := t.TempDir()
		symlink(t, target, filepath.Join(out, "b.png"))
		wantRefused(t, dir, []string{"images", a, "--save", out, "--force"}, "b.png "+reason, "nothing was saved")
		wantRefused(t, dir, []string{"images", a, "--save", out}, "b.png")
		wantFiles(t, out, "b.png")
	}
}

func TestImagesSaveStaysInTheFolder(t *testing.T) {
	t.Parallel()

	dir, a := withImages(t, "../../evil.png", `..\..\evil.exe`)
	tmp := filepath.Join(t.TempDir(), "x", "y")
	mustRun(t, dir, "images", a, "--save", tmp+"/")
	wantFiles(t, tmp, "evil.exe.png", "evil.png")
}

func TestImagesMissing(t *testing.T) {
	t.Parallel()

	dir, a := withImages(t, "a.png", "b\x1b.png")
	loseImage(t, dir, a, 2)
	tmp := t.TempDir()
	const reason = "image 2 b.png: not on this machine; tasker sync gets it if the remote still has it"
	wantRefused(t, dir, []string{"images", a, "--save", tmp}, reason)
	wantFiles(t, tmp, "a.png")

	// Nothing to save: the folder is not made either.
	wantRefused(t, dir, []string{"images", a, "2", "--save", tmp + "/new/"}, reason)
	// Told beside another failure too.
	wantRefused(t, dir, []string{"images", a, "--save", tmp}, reason, "--force")
	wantFiles(t, tmp, "a.png")
}

// Serial: it swaps the viewer.
func TestImagesOpen(t *testing.T) {
	dir, a := withImages(t, "a.png", "b.png")
	var opened []int
	var fail error
	cli.StubViewer(t, func(files []task.ImageFile) error {
		opened = nil
		for _, f := range files {
			opened = append(opened, f.Image.Number)
		}
		return fail
	})
	mustRun(t, dir, "images", a, "--open")
	if !slices.Equal(opened, []int{1, 2}) {
		t.Errorf("opened %v, want all", opened)
	}
	mustRun(t, dir, "images", a, "2", "--open")
	if !slices.Equal(opened, []int{2}) {
		t.Errorf("opened %v, want 2", opened)
	}
	wantRefused(t, dir, []string{"images", a, "--open", "some/path"}, `"some/path"`)

	loseImage(t, dir, a, 1)
	wantRefused(t, dir, []string{"images", a, "--open"}, "image 1 a.png: not on this machine")
	if !slices.Equal(opened, []int{2}) {
		t.Errorf("opened %v, want the one that is here", opened)
	}
	opened = nil
	wantRefused(t, dir, []string{"images", a, "1", "--open"}, "image 1 a.png: not on this machine")
	if opened != nil {
		t.Errorf("the viewer was started for %v", opened)
	}
	fail = errors.New("tasker: no viewer")
	wantRefused(t, dir, []string{"images", a, "2", "--open"}, "tasker: no viewer")
}

func TestImagesRemoveNeedsANumber(t *testing.T) {
	t.Parallel()

	dir, a := withImages(t, "a.png", "b.png", "c.png")
	wantRefused(t, dir, []string{"images", a, "--remove"}, "number")
	wantRefused(t, dir, []string{"images", a, "--remove", "1", "4"}, "has no image 4")

	before := boardSubjects(t, dir)
	out := mustRun(t, dir, "images", a, "--remove", "2")
	wantHeadline(t, out, "Task "+a+" image 2 removed")
	requireOneCommit(t, dir, before, "tasker: remove image "+headerRef(t, dir, a))
	wantImages(t, dir, a, "1 a.png", "3 c.png")

	wantHeadline(t, mustRun(t, dir, "images", a, "3", "1", "3", "--remove"), "Task "+a+" images 3, 1 removed")
	wantImages(t, dir, a)
}

func TestImagesRename(t *testing.T) {
	t.Parallel()

	dir, a := withImages(t, "a.png", "b.png")
	wantRefused(t, dir, []string{"images", a, "--rename", "x"}, "one image")
	wantRefused(t, dir, []string{"images", a, "1", "2", "--rename", "x"}, "one image")
	wantRefused(t, dir, []string{"images", a, "1", "--rename", ".."}, `".."`)
	wantRefused(t, dir, []string{"images", a, "3", "--rename", "x"}, "has no image 3")

	before := boardSubjects(t, dir)
	wantHeadline(t, mustRun(t, dir, "images", a, "1", "--rename", "x"), "Task "+a+" image 1 renamed")
	requireOneCommit(t, dir, before, "tasker: rename image "+headerRef(t, dir, a))
	wantImages(t, dir, a, "1 x.png", "2 b.png")

	before = boardSubjects(t, dir)
	wantHeadline(t, mustRun(t, dir, "images", a, "1", "--rename", "x.png"), "Task "+a+" image 1 already has that name")
	if after := boardSubjects(t, dir); len(after) != len(before) {
		t.Errorf("a rename to the same name wrote %q", after[0])
	}
}

func TestImagesOneActionAtATime(t *testing.T) {
	t.Parallel()

	dir, a := withImages(t, "a.png")
	actions := [][]string{{"--save"}, {"--open"}, {"--rename", "x"}, {"--remove"}}
	for i, one := range actions {
		for _, other := range actions[i+1:] {
			args := append([]string{"images", a, "1"}, append(slices.Clone(one), other...)...)
			wantRefused(t, dir, args, one[0][2:], other[0][2:])
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a.png")); err == nil {
		t.Error("a refused command saved the image")
	}
}

// --save takes no value after a space, so in this order the path is read as the
// task.
func TestImagesSaveBeforeTheTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "Task"), "created")
	wantRefused(t, dir, []string{"images", "--save", "out/", a}, `no task matching "out/"`, "tasker images "+a+" --save out/")
	_, errOut, _ := run(t, dir, "images", "--save", "out/", "zz9")
	if want := "tasker: no task matching \"out/\"\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
}
