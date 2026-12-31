package app_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// testPicture is a small file; another shade is another file.
func testPicture(t *testing.T, name string, shade uint8) attachment.Prepared {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	m.Set(0, 0, color.NRGBA{R: shade, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	return prepared(t, buf.Bytes(), name)
}

func testJPEG(t *testing.T, name string) attachment.Prepared {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 3, 2)), nil); err != nil {
		t.Fatal(err)
	}
	return prepared(t, buf.Bytes(), name)
}

func prepared(t *testing.T, data []byte, name string) attachment.Prepared {
	t.Helper()
	p, err := attachment.Prepare(data, name, true)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func attach(t *testing.T, a *app.App, id string, imgs ...attachment.Prepared) []task.File {
	t.Helper()
	got, err := a.AttachFiles(id, imgs)
	if err != nil {
		t.Fatalf("AttachFiles: %v", err)
	}
	if len(got) != len(imgs) {
		t.Fatalf("AttachFiles = %d files, want %d", len(got), len(imgs))
	}
	return got
}

// wantFiles checks the files on the board, written "<number> <name>".
func wantFiles(t *testing.T, a *app.App, id string, want ...string) {
	t.Helper()
	var got []string
	for _, im := range a.Board().Tasks[id].Files {
		got = append(got, strings.TrimSpace(strconv.Itoa(im.Number)+" "+im.Name))
	}
	if !slices.Equal(got, want) {
		t.Errorf("files = %q, want %q", got, want)
	}
}

func fileRef(hash string) string { return "refs/tasker/files/" + hash }

func fileHeld(t *testing.T, dir, hash string) bool {
	t.Helper()
	cmd := exec.Command("git", "for-each-ref", fileRef(hash))
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return len(out) > 0
}

// writeBlob stores data as an ordinary file of the repository.
func writeBlob(t *testing.T, dir, data string) string {
	t.Helper()
	cmd := exec.Command("git", "hash-object", "-w", "--stdin")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func strangeFile(number int, hash, name string) task.File {
	return task.File{Number: number, Hash: hash, Format: "png", Width: 3, Height: 2, Bytes: 9, Added: time.Unix(5, 0), Name: name}
}

func TestAttachNumbers(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p := testPicture(t, "a.png", 1)
		first := attach(t, a, id, p, testPicture(t, "b.png", 2))[0]
		if first.Number != 1 || first.Width != 3 || first.Height != 2 || first.Bytes != len(p.Data) || time.Since(first.Added) > time.Minute {
			t.Errorf("attached %+v", first)
		}
		if on := a.Board().Tasks[id].Files[0]; on != first {
			t.Errorf("returned %+v, the board has %+v", first, on)
		}
		remove := func(n int) {
			t.Helper()
			if gone, err := a.RemoveFiles(id, []int{n, n}); err != nil || len(gone) != 1 || gone[0].Number != n {
				t.Fatalf("RemoveFiles(%d) = %v, %v", n, gone, err)
			}
		}
		remove(2)
		attach(t, a, id, testPicture(t, "c.png", 3))
		wantFiles(t, a, id, "1 a.png", "3 c.png")
		remove(3)
		attach(t, a, id, testPicture(t, "", 4))
		wantFiles(t, a, id, "1 a.png", "4")
	})
}

func TestAttachSeveralIsOneWrite(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		before := testrepo.WriteCount(t, dir, id)
		attach(t, a, id, testPicture(t, "a.png", 1), testPicture(t, "b.png", 2))
		if got := testrepo.WriteCount(t, dir, id) - before; got != 1 {
			t.Errorf("%d writes, want 1", got)
		}
		wantFiles(t, a, id, "1 a.png", "2 b.png")
	})
}

// A refused attach leaves no ref behind: nothing would ever delete it.
func TestAttachRefusedStoresNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	p := testPicture(t, "a.png", 1)
	var id string
	withApp(t, dir, func(a *app.App) {
		id = mustCreate(t, a, "Task", "")
		if _, err := a.AttachFiles("nosuch", []attachment.Prepared{p}); !errors.Is(err, task.ErrNotFound) {
			t.Errorf("AttachFiles on no task: %v, want ErrNotFound", err)
		}
		var none *app.NoFileError
		if _, _, err := a.ReplaceFile(id, 4, p); !errors.As(err, &none) || none.Number != 4 {
			t.Errorf("ReplaceFile of no file: %v, want NoFileError", err)
		} else if want := "tasker: " + render.HeaderRef(a.Board().Tasks[id]) + " has no file 4"; err.Error() != want {
			t.Errorf("error %q, want %q", err, want)
		}
	})
	for _, key := range []string{"user.name", "user.email", "tasker.identity"} {
		gitConfigUnsetAll(t, dir, key)
	}
	withApp(t, dir, func(a *app.App) {
		if _, err := a.AttachFiles(id, []attachment.Prepared{p}); err == nil {
			t.Error("attached without an author")
		}
	})
	if hash := writeBlob(t, dir, string(p.Data)); fileHeld(t, dir, hash) {
		t.Error("the picture is held")
	}
}

// A number above the cap would not parse, so the file would be lost.
func TestAttachNumbersPastTheCap(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })
	setRawLabels(t, dir, id, []string{strangeFile(task.MaxFileNumber-1, strings.Repeat("a", 40), "far.png").Label()}, nil)
	withApp(t, dir, func(a *app.App) {
		one, two := testPicture(t, "a.png", 1), testPicture(t, "b.png", 2)
		if got := attach(t, a, id, one); got[0].Number != task.MaxFileNumber {
			t.Errorf("number %d, want the highest", got[0].Number)
		}
		// Past the highest come the lowest that the task never used.
		if got := attach(t, a, id, two); got[0].Number != 1 {
			t.Errorf("number %d, want 1", got[0].Number)
		}
		if _, err := a.RemoveFiles(id, []int{1}); err != nil {
			t.Fatal(err)
		}
		if got := attach(t, a, id, testPicture(t, "c.png", 3), testPicture(t, "d.png", 4)); got[0].Number != 2 || got[1].Number != 3 {
			t.Errorf("numbers %d and %d, want 2 and 3", got[0].Number, got[1].Number)
		}
	})
}

func TestReplaceKeepsNumberAndName(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		old := attach(t, a, id, testPicture(t, "shot.png", 1), testPicture(t, "", 2))[0]
		replace := func(n int, p attachment.Prepared, want string) {
			t.Helper()
			got, changed, err := a.ReplaceFile(id, n, p)
			if err != nil {
				t.Fatalf("ReplaceFile: %v", err)
			}
			if !changed {
				t.Error("ReplaceFile says nothing changed")
			}
			if got.Number != n || got.Name != want {
				t.Errorf("file %d %q, want %d %q", got.Number, got.Name, n, want)
			}
			if on, _ := a.Board().Tasks[id].FileNumbered(n); on != got {
				t.Errorf("returned %+v, the board has %+v", got, on)
			}
			if got.Hash == old.Hash || !fileHeld(t, dir, got.Hash) {
				t.Errorf("hash %s: not a new file that is held", got.Hash)
			}
		}
		replace(1, testPicture(t, "", 3), "shot.png")
		replace(1, testJPEG(t, ""), "shot.jpg")
		replace(1, testPicture(t, "new.png", 4), "new.png")
		replace(2, testPicture(t, "", 5), "")
		wantFiles(t, a, id, "1 new.png", "2")
	})
}

func TestRenameFile(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		before := attach(t, a, id, testPicture(t, "a.png", 1), testJPEG(t, "b.jpg"))
		for _, tc := range []struct {
			number  int
			name    string
			changed bool
			want    string
		}{
			{1, "../x", true, "x.png"},
			{1, "../x", false, "x.png"},
			{1, "x.png", false, "x.png"},
			{2, "y.png", true, "y.jpg"},
		} {
			changed, err := a.RenameFile(id, tc.number, tc.name)
			if err != nil || changed != tc.changed {
				t.Errorf("RenameFile(%d, %q) = %v, %v; want %v", tc.number, tc.name, changed, err, tc.changed)
			}
			want := before[tc.number-1]
			want.Name = tc.want
			if got, _ := a.Board().Tasks[id].FileNumbered(tc.number); got != want {
				t.Errorf("after %q: %+v, want %+v", tc.name, got, want)
			}
		}
		for _, bad := range []string{"", "../", " .. "} {
			if _, err := a.RenameFile(id, 1, bad); err == nil {
				t.Errorf("RenameFile(%q) succeeded", bad)
			}
		}
		var none *app.NoFileError
		if _, err := a.RenameFile(id, 9, "z"); !errors.As(err, &none) {
			t.Errorf("RenameFile of no file: %v, want NoFileError", err)
		}

		// Without the data the old name tells the format.
		gitIn(t, dir, "update-ref", "-d", fileRef(before[1].Hash))
		if _, err := a.RenameFile(id, 2, "z"); err != nil {
			t.Fatal(err)
		}
		wantFiles(t, a, id, "1 x.png", "2 z.jpg")
	})
}

func TestRemoveFilesChecksFirst(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		attach(t, a, id, testPicture(t, "a.png", 1), testPicture(t, "b.png", 2))
		var none *app.NoFileError
		if _, err := a.RemoveFiles(id, []int{1, 9}); !errors.As(err, &none) || none.Number != 9 {
			t.Errorf("err = %v, want NoFileError for 9", err)
		}
		wantFiles(t, a, id, "1 a.png", "2 b.png")

		before := testrepo.WriteCount(t, dir, id)
		if gone, err := a.RemoveFiles(id, []int{2, 1}); err != nil || len(gone) != 2 {
			t.Fatalf("RemoveFiles = %v, %v", gone, err)
		}
		wantFiles(t, a, id)
		if got := testrepo.WriteCount(t, dir, id) - before; got != 1 {
			t.Errorf("%d writes, want 1", got)
		}
	})
}

// A record another program wrote may be spelled in a way tasker's own is not.
func TestRemoveFileSpelledOtherwise(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })
	own := strangeFile(1, strings.Repeat("a", 40), "a b.png").Label()
	other := strings.Replace(own, "a%20b", "%61%20b", 1)
	if other == own {
		t.Fatal("the label is not spelled otherwise")
	}
	setRawLabels(t, dir, id, []string{other}, nil)
	withApp(t, dir, func(a *app.App) {
		wantFiles(t, a, id, "1 a b.png")
		if _, err := a.RemoveFiles(id, []int{1}); err != nil {
			t.Fatal(err)
		}
		wantFiles(t, a, id)
	})
}

func TestFilesNames(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) {
		id = mustCreate(t, a, "Task", "")
		attach(t, a, id, testPicture(t, "shot.png", 1), testPicture(t, "Shot.PNG", 2), testPicture(t, "shot-2.png", 3), testPicture(t, "", 4))
	})
	withApp(t, dir, func(a *app.App) {
		check := func(numbers []int, want ...string) {
			t.Helper()
			files, missing, err := a.Files(id, numbers)
			if err != nil || len(missing) != 0 {
				t.Fatalf("Files = missing %v, %v", missing, err)
			}
			var got []string
			for _, f := range files {
				got = append(got, f.Name)
				if len(f.Data) != f.File.Bytes {
					t.Errorf("%s: %d bytes, want %d", f.Name, len(f.Data), f.File.Bytes)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("names %q, want %q", got, want)
			}
		}
		tk := a.Board().Tasks[id]
		check(nil, "shot.png", "Shot-2.PNG", "shot-2-2.png", tk.Alias+"-"+id[:7]+"-4.png")
		check([]int{2, 2}, "Shot.PNG")

		var none *app.NoFileError
		if _, _, err := a.Files(id, []int{1, 7}); !errors.As(err, &none) || none.Number != 7 {
			t.Errorf("err = %v, want NoFileError for 7", err)
		}

		// The names of a record from elsewhere are cleaned, and the ending is
		// that of the content.
		evil, bad := tk.Files[0], tk.Files[0]
		evil.Number, evil.Name = 5, "../../evil.gif"
		bad.Number, bad.Name = 6, ".."
		setRawLabels(t, dir, id, []string{evil.Label(), bad.Label()}, nil)
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		check([]int{5, 6}, "evil.png", tk.Alias+"-"+id[:7]+"-6.png")

		// A closed task can have lost its alias to a new one.
		r, err := gitbug.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Close() }()
		if err := errors.Join(r.SetClosed(id, true), r.SetLabels(id, nil, []string{task.AliasPrefix + tk.Alias})); err != nil {
			t.Fatal(err)
		}
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		check([]int{4}, id[:7]+"-4.png")
	})
}

// A ticket from another board can name any file of this repository: only a file
// held by a ref is read out.
func TestFilesGivesOnlyHeldFiles(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })
	p := testPicture(t, "a.png", 1)
	unheld := writeBlob(t, dir, string(p.Data))
	notAPicture := writeBlob(t, dir, "secret")
	gitIn(t, dir, "update-ref", fileRef(notAPicture), notAPicture)
	setRawLabels(t, dir, id, []string{
		strangeFile(1, unheld, "a.png").Label(),
		strangeFile(2, notAPicture, "b.png").Label(),
		strangeFile(3, strings.Repeat("a", 40), "c.png").Label(),
	}, nil)

	withApp(t, dir, func(a *app.App) {
		attach(t, a, id, testPicture(t, "d.png", 2))
		files, missing, err := a.Files(id, nil)
		if err != nil {
			t.Fatal(err)
		}
		// Data that is no picture is an ordinary file, whatever the record says.
		if len(files) != 2 || files[0].Name != "b.png" || string(files[0].Data) != "secret" || files[1].Name != "d.png" {
			t.Errorf("files = %+v, want b.png and d.png", files)
		}
		if len(missing) != 2 {
			t.Fatalf("missing = %+v, want 2", missing)
		}
		for i, m := range missing {
			if m.File.Number != 1+2*i || m.State != task.FileAway {
				t.Errorf("missing %d: file %d, state %v, want away", i, m.File.Number, m.State)
			}
		}
		if _, err := a.RenameFile(id, 1, "z"); err != nil {
			t.Fatal(err)
		}
		if fileHeld(t, dir, unheld) {
			t.Error("a file a ticket names became a held file")
		}
	})
}

// A failed hold is told, but the file is on the ticket all the same.
func TestAttachReportsAFailedHold(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p := testPicture(t, "a.png", 1)
		ref, other := fileRef(writeBlob(t, dir, string(p.Data))), writeBlob(t, dir, "other")
		a.SetFileLabelsForTest(func(write func() error) error {
			gitIn(t, dir, "update-ref", ref, other)
			return write()
		})
		got, err := a.AttachFiles(id, []attachment.Prepared{p})
		if err == nil || len(got) != 1 {
			t.Errorf("AttachFiles = %v, %v; want the file and an error", got, err)
		}
		wantFiles(t, a, id, "1 a.png")
	})
}

func TestAttachReadBackFailureReportsTheFiles(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		a.SetReloadForTest(func(func() error) error { return errDiskFull })
		got, err := a.AttachFiles(id, []attachment.Prepared{testPicture(t, "a.png", 1)})
		if !errors.Is(err, app.ErrReadBack) || len(got) != 1 {
			t.Errorf("AttachFiles = %v, %v; want the file and ErrReadBack", got, err)
		}
	})
}

// markCleaned says on the task in dir that the file f was cleaned up, as
// tasker cleanup in another process does.
func markCleaned(t *testing.T, dir, id string, f task.File) {
	t.Helper()
	setRawLabels(t, dir, id, []string{task.CleanedMark{Hash: f.Hash, Added: f.Added, When: cleanedOn}.Label()}, nil)
}

var cleanedOn = time.Unix(1798700000, 0)

// wantUses checks what the board in dir makes of the file.
func wantUses(t *testing.T, dir, hash string, wanted, cleaned bool) {
	t.Helper()
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	uses, err := r.FileUses()
	if err != nil || uses.Wanted[hash] != wanted || uses.Cleaned[hash] != cleaned {
		t.Errorf("uses = %+v, %v; want wanted %v and cleaned %v", uses, err, wanted, cleaned)
	}
}

func TestFileState(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		im := attach(t, a, id, testPicture(t, "a.png", 1))[0]
		want := func(when string, state task.FileState) {
			t.Helper()
			if got := a.FileState(im); got != state {
				t.Errorf("%s: state %v, want %v", when, got, state)
			}
		}
		want("attached", task.FileHere)
		gitIn(t, dir, "update-ref", "-d", fileRef(im.Hash))
		want("remembered", task.FileHere)
		a.RefreshFiles()
		want("refreshed", task.FileAway)
		if never := strangeFile(9, strings.Repeat("a", 40), ""); a.FileState(never) != task.FileAway {
			t.Error("a file no board named is not away")
		}

		if _, err := a.SetStatuses([]string{id}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
		a.SetFileNowForTest(time.Now().Add(400 * 24 * time.Hour))
		want("closed long ago", task.FileAway)

		// The data can still be here, before the sync that deletes it.
		gitIn(t, dir, "update-ref", fileRef(im.Hash), im.Hash)
		markCleaned(t, dir, id, im)
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		want("marked", task.FileCleaned)
		files, missing, err := a.Files(id, nil)
		if err != nil || len(files) != 0 || len(missing) != 1 || missing[0] != (task.MissingFile{File: im, State: task.FileCleaned, Cleaned: cleanedOn}) {
			t.Errorf("Files = %d files, missing %+v, %v; want it cleaned up", len(files), missing, err)
		}
	})
}

// Two tickets can hold the very same record, of which one was cleaned up.
func TestFileStateOfARecordOnTwoTickets(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		x, y := mustCreate(t, a, "X", ""), mustCreate(t, a, "Y", "")
		im := attach(t, a, x, testPicture(t, "a.png", 1))[0]
		setRawLabels(t, dir, y, []string{im.Label()}, nil)
		markCleaned(t, dir, x, im)
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		for range 20 { // the board's tasks come in any order
			if got := a.FileState(im); got != task.FileHere {
				t.Fatalf("state %v, want here", got)
			}
		}
	})
}

// Cleaned up, and then wanted after all: the file is back, and stays so.
func TestAttachCleanedAgain(t *testing.T) {
	t.Parallel()

	for _, dropped := range []bool{false, true} {
		remote, dir, b := syncPair(t)
		withApp(t, dir, func(a *app.App) {
			id := mustCreate(t, a, "Task", "")
			p := testPicture(t, "a.png", 1)
			a.SetFileNowForTest(time.Now().Add(time.Hour)) // the clock was ahead
			old := attach(t, a, id, p)[0]
			syncMoves(t, dir, 1, 0)
			syncMoves(t, b, 0, 1)
			markCleaned(t, dir, id, old)
			wantUses(t, dir, old.Hash, false, true)
			a.SetFileNowForTest(time.Now())
			a.SetFileLabelsForTest(func(write func() error) error {
				if dropped { // by a sync in another process
					gitIn(t, dir, "update-ref", "-d", fileRef(old.Hash))
				}
				return write()
			})
			again := attach(t, a, id, p)[0]
			if again.Hash != old.Hash || !again.Added.After(old.Added) {
				t.Errorf("attached %+v after %+v, want the same content, added later", again, old)
			}
			for _, when := range []string{"at once", "after a sync"} {
				if got := a.FileState(again); got != task.FileHere {
					t.Errorf("dropped %v, %s: state %v, want here", dropped, when, got)
				}
				if got := a.FileState(old); got != task.FileCleaned {
					t.Errorf("dropped %v, %s: the old record's state %v, want cleaned up", dropped, when, got)
				}
				files, missing, err := a.Files(id, nil)
				if err != nil || len(files) != 1 || files[0].File != again || len(missing) != 1 || missing[0].File != old {
					t.Errorf("dropped %v, %s: Files = %d files, missing %+v, %v", dropped, when, len(files), missing, err)
				}
				wantUses(t, dir, old.Hash, true, false)
				wantHeld(t, "A", dir, old.Hash, true)
				for _, d := range []string{dir, b, dir} {
					syncMoves(t, d, 0, 0)
				}
				if err := a.Reload(); err != nil {
					t.Fatal(err)
				}
			}
			wantHeld(t, "the remote", remote, old.Hash, true)
			wantHeld(t, "B", b, old.Hash, true)
		})
	}
}

func TestReplaceCleanedWithItself(t *testing.T) {
	t.Parallel()

	remote, dir, _ := syncPair(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p := testPicture(t, "a.png", 1)
		old := attach(t, a, id, p, p)
		syncMoves(t, dir, 1, 0)
		markCleaned(t, dir, id, old[0])
		markCleaned(t, dir, id, old[1])
		syncMoves(t, dir, 0, 0)
		wantHeld(t, "the remote", remote, old[0].Hash, false)
		wantHeld(t, "A", dir, old[0].Hash, false)

		again, changed, err := a.ReplaceFile(id, 1, p)
		if err != nil {
			t.Fatal(err)
		}
		if !changed {
			t.Error("a cleaned up file replaced by itself: changed = false")
		}
		if again.Hash != old[0].Hash || again.Number != 1 || !again.Added.After(old[0].Added) {
			t.Errorf("replaced by %+v, want the same content, added later than %+v", again, old[0])
		}
		sent := 1
		for _, when := range []string{"at once", "after a sync"} {
			if got := a.FileState(again); got != task.FileHere {
				t.Errorf("%s: state %v, want here", when, got)
			}
			if got := a.FileState(old[1]); got != task.FileCleaned {
				t.Errorf("%s: the old record's state %v, want cleaned up", when, got)
			}
			wantUses(t, dir, again.Hash, true, false)
			syncMoves(t, dir, sent, 0)
			sent = 0
			if err := a.Reload(); err != nil {
				t.Fatal(err)
			}
		}
		wantHeld(t, "the remote", remote, again.Hash, true)
		wantHeld(t, "A", dir, again.Hash, true)
	})
}

// A mark for one of them must not cover another.
func TestAttachTheSameTwiceAtOnce(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p, other := testPicture(t, "a.png", 1), testPicture(t, "b.png", 2)
		now := time.Unix(1798639200, 0)
		a.SetFileNowForTest(now)
		files := attach(t, a, id, p, other, p, p)
		for i, want := range []int64{0, 0, 1, 2} {
			if got := files[i].Added.Unix() - now.Unix(); got != want {
				t.Errorf("file %d was added %d s after the attach, want %d", files[i].Number, got, want)
			}
		}
	})
}

// A mark made elsewhere may be for a record that is off this ticket by now, so
// a new one is later than that too.
func TestAttachIsLaterThanARemovedRecord(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p := testPicture(t, "a.png", 1)
		now := time.Unix(1798639200, 0)
		a.SetFileNowForTest(now)
		old := attach(t, a, id, p)[0]
		removeFiles(t, a, id, 1)
		a.SetFileNowForTest(now.Add(-time.Hour))
		again := attach(t, a, id, p)[0]
		if !again.Added.After(old.Added) {
			t.Errorf("attached again at %v, want after %v", again.Added, old.Added)
		}
		replaceFile(t, a, id, 2, testPicture(t, "", 2))
		replaceFile(t, a, id, 2, p)
		if back, _ := a.Board().Tasks[id].FileNumbered(2); !back.Added.After(again.Added) {
			t.Errorf("replaced back at %v, want after %v", back.Added, again.Added)
		}
	})
}

// No record can be later than the last time one may name.
func TestAttachRefusesPastTheLastTime(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p := testPicture(t, "a.png", 1)
		old := attach(t, a, id, p)[0]
		last := old
		last.Added = time.Unix(1<<40, 0)
		markCleaned(t, dir, id, last)
		tip := boardTip(t, dir)
		if got, err := a.AttachFiles(id, []attachment.Prepared{p}); err == nil || len(got) != 0 {
			t.Errorf("AttachFiles = %v, %v; want an error", got, err)
		}
		if got, _, err := a.ReplaceFile(id, 1, p); err == nil {
			t.Errorf("ReplaceFile = %v, want an error", got)
		}
		if got := boardTip(t, dir); got != tip {
			t.Error("a refused attach wrote to the board")
		}
		attach(t, a, id, testPicture(t, "b.png", 2))
	})
}

// Another process may delete the ref between the storing and the label.
func TestAttachAgainKeepsTheFile(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		x, y := mustCreate(t, a, "X", ""), mustCreate(t, a, "Y", "")
		p := testPicture(t, "a.png", 1)
		hash := attach(t, a, x, p)[0].Hash
		a.SetFileLabelsForTest(func(write func() error) error {
			gitIn(t, dir, "update-ref", "-d", fileRef(hash))
			return write()
		})
		attach(t, a, y, p)
		wantHeld(t, "the repository", dir, hash, true)
	})
}

func TestAttachDeletesNothing(t *testing.T) {
	t.Parallel()

	for name, change := range map[string]func(t *testing.T, a *app.App, id string){
		"attach":  func(t *testing.T, a *app.App, id string) { attach(t, a, id, testPicture(t, "c.png", 3)) },
		"replace": func(t *testing.T, a *app.App, id string) { replaceFile(t, a, id, 1, testPicture(t, "", 3)) },
	} {
		dir := testrepo.New(t)
		withApp(t, dir, func(a *app.App) {
			closed, open := mustCreate(t, a, "Closed", ""), mustCreate(t, a, "Open", "")
			done := attach(t, a, closed, testPicture(t, "a.png", 1))[0]
			files := attach(t, a, open, testPicture(t, "b.png", 2), testPicture(t, "gone.png", 4), testPicture(t, "marked.png", 5))
			removeFiles(t, a, open, 2)
			markCleaned(t, dir, open, files[2])
			if _, err := a.SetStatuses([]string{closed}, task.StatusDone, false); err != nil {
				t.Fatal(err)
			}
			a.SetFileNowForTest(time.Now().Add(400 * 24 * time.Hour))
			change(t, a, open)
			for _, f := range append(files, done) {
				if !fileHeld(t, dir, f.Hash) {
					t.Errorf("%s: %s is gone", name, f.Name)
				}
			}
		})
	}
}

func TestUndoAttachKeepsAMark(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p := testPicture(t, "a.png", 1)
		old := attach(t, a, id, p)[0]
		var again task.File
		step := act(t, a, func() error { again = attach(t, a, id, p)[0]; return nil })
		markCleaned(t, dir, id, old)
		markCleaned(t, dir, id, again)
		revert(t, a, step)
		wantFiles(t, a, id, "1 a.png")
		tk := a.Board().Tasks[id]
		if when, ok := tk.CleanedAt(old); !ok || !when.Equal(cleanedOn) || len(tk.Cleaned) != 2 {
			t.Errorf("CleanedAt = %v, %v with marks %+v; want both still there", when, ok, tk.Cleaned)
		}
	})
}

// Another process may have changed the task since the board was loaded.
func TestFilesOnABoardThatMoved(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		attach(t, a, id, testPicture(t, "a.png", 1), testPicture(t, "b.png", 2))
		withApp(t, dir, func(other *app.App) {
			if _, err := other.RemoveFiles(id, []int{1}); err != nil {
				t.Fatal(err)
			}
		})
		var none *app.NoFileError
		if got, err := a.RemoveFiles(id, []int{1}); !errors.As(err, &none) || len(got) != 0 {
			t.Errorf("RemoveFiles = %v, %v; want that there is no file 1", got, err)
		}

		withApp(t, dir, func(other *app.App) {
			if _, err := other.RemoveFiles(id, []int{2}); err != nil {
				t.Fatal(err)
			}
		})
		if got, _, err := a.ReplaceFile(id, 2, testPicture(t, "c.png", 3)); !errors.As(err, &none) {
			t.Errorf("ReplaceFile = %v, %v; want that there is no file 2", got, err)
		}
		wantFiles(t, a, id)
	})
}

// A sync elsewhere fetches a file without moving the board.
func TestFileStateFindsWhatASyncElsewhereFetched(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		now := time.Now()
		a.SetFileNowForTest(now)
		id := mustCreate(t, a, "Task", "")
		im := attach(t, a, id, testPicture(t, "a.png", 1))[0]
		gitIn(t, dir, "update-ref", "-d", fileRef(im.Hash))
		a.RefreshFiles()
		if got := a.FileState(im); got != task.FileAway {
			t.Fatalf("state %v, want away", got)
		}
		gitIn(t, dir, "update-ref", fileRef(im.Hash), im.Hash)
		if got := a.FileState(im); got != task.FileAway {
			t.Errorf("at once: state %v, want the one remembered", got)
		}
		a.SetFileNowForTest(now.Add(6 * time.Second))
		if got := a.FileState(im); got != task.FileHere {
			t.Errorf("after 6 seconds: state %v, want here", got)
		}
	})
}

// gitTrace is the git commands that fn runs. Serial: it sets the environment.
func gitTrace(t *testing.T, fn func()) string {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	fn()
	t.Setenv("GIT_TRACE", "0")
	out, err := os.ReadFile(trace)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(out)
}

// A view asks at every redraw, so a file that stays away starts no git each
// time. Serial: it sets the environment.
func TestFileStateStartsGitOnce(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		im := attach(t, a, id, testPicture(t, "a.png", 1))[0]
		gitIn(t, dir, "update-ref", "-d", fileRef(im.Hash))
		a.SetFileNowForTest(time.Now())
		a.RefreshFiles()
		trace := gitTrace(t, func() {
			if got := a.FileState(im); got != task.FileAway {
				t.Errorf("state %v, want away", got)
			}
		})
		if n := strings.Count(trace, "built-in: git"); n != 1 {
			t.Errorf("the first ask ran %d git commands, want 1:\n%s", n, trace)
		}
		if trace := gitTrace(t, func() { a.FileState(im) }); trace != "" {
			t.Errorf("the second ask ran git:\n%s", trace)
		}
	})
}

// Anyone who can write the remote decides how large what a sync fetches is.
// Serial: it sets the environment.
func TestFilesLeavesOutWhatIsTooLarge(t *testing.T) {
	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })
	p := testPicture(t, "a.png", 1)
	fits := writeBlob(t, dir, string(p.Data)+strings.Repeat("x", picture.MaxStored-len(p.Data)))
	large := writeBlob(t, dir, string(p.Data)+strings.Repeat("x", picture.MaxStored+1-len(p.Data)))
	for _, h := range []string{fits, large} {
		gitIn(t, dir, "update-ref", fileRef(h), h)
	}
	setRawLabels(t, dir, id, []string{strangeFile(1, fits, "a.png").Label(), strangeFile(2, large, "b.png").Label()}, nil)
	withApp(t, dir, func(a *app.App) {
		for i, want := range []task.FileState{task.FileHere, task.FileTooLarge} {
			if f := a.Board().Tasks[id].Files[i]; a.FileState(f) != want {
				t.Errorf("file %d is listed as %v, want %v", f.Number, a.FileState(f), want)
			}
		}
		trace := gitTrace(t, func() {
			files, missing, err := a.Files(id, nil)
			if err != nil || len(files) != 1 || files[0].File.Number != 1 {
				t.Fatalf("Files = %d files, %v; want file 1", len(files), err)
			}
			if len(missing) != 1 || missing[0].State != task.FileTooLarge {
				t.Errorf("missing = %+v, want file 2 as too large", missing)
			}
		})
		if strings.Contains(trace, "cat-file blob "+large) {
			t.Errorf("the large one was read:\n%s", trace)
		}
	})
}

// Files looks anew, and what it finds is what a view shows from then on.
func TestFilesRefreshesTheStates(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		im := attach(t, a, id, testPicture(t, "a.png", 1))[0]
		if got := a.FileState(im); got != task.FileHere {
			t.Fatalf("state %v, want here", got)
		}
		gitIn(t, dir, "update-ref", "-d", fileRef(im.Hash))
		if _, missing, err := a.Files(id, nil); err != nil || len(missing) != 1 {
			t.Fatalf("Files = missing %+v, %v; want the file", missing, err)
		}
		if got := a.FileState(im); got != task.FileAway {
			t.Errorf("state %v, want away", got)
		}
		gitIn(t, dir, "update-ref", fileRef(im.Hash), im.Hash)
		if files, _, err := a.Files(id, nil); err != nil || len(files) != 1 {
			t.Fatalf("Files = %d files, %v; want the file", len(files), err)
		}
		if got := a.FileState(im); got != task.FileHere {
			t.Errorf("state %v, want here", got)
		}
	})
}

func TestAttachReportsBothFailures(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p := testPicture(t, "a.png", 1)
		ref, other := fileRef(writeBlob(t, dir, string(p.Data))), writeBlob(t, dir, "other")
		a.SetFileLabelsForTest(func(write func() error) error {
			gitIn(t, dir, "update-ref", ref, other)
			return write()
		})
		a.SetReloadForTest(func(func() error) error { return errDiskFull })
		got, err := a.AttachFiles(id, []attachment.Prepared{p})
		if len(got) != 1 || !errors.Is(err, app.ErrReadBack) || !errors.Is(err, errDiskFull) || !strings.Contains(err.Error(), "its data may be lost") {
			t.Errorf("AttachFiles = %v, %v; want the file and both failures", got, err)
		}
	})
}

// textFile is an ordinary file; another text is another file.
func textFile(t *testing.T, name, text string) attachment.Prepared {
	t.Helper()
	return prepared(t, []byte(text), name)
}

func fileNames(t *testing.T, a *app.App, id string) []string {
	t.Helper()
	files, missing, err := a.Files(id, nil)
	if err != nil || len(missing) != 0 {
		t.Fatalf("Files = missing %v, %v", missing, err)
	}
	var got []string
	for _, f := range files {
		got = append(got, f.Name)
	}
	return got
}

func TestFilesSameNameWithoutEnding(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		attach(t, a, id, textFile(t, "Makefile", "all:"), textFile(t, "Makefile", "clean:"),
			textFile(t, "makefile", "x"), textFile(t, "a.tar.gz", "1"), textFile(t, "a.tar.gz", "2"))
		got := fileNames(t, a, id)
		want := []string{"Makefile", "Makefile-2", "makefile-3", "a.tar.gz", "a-2.tar.gz"}
		if !slices.Equal(got, want) {
			t.Errorf("names %q, want %q", got, want)
		}
	})
}

func TestUnnamedFile(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		attach(t, a, id, textFile(t, "", "no name"))
		tk := a.Board().Tasks[id]
		want := tk.Alias + "-" + id[:7] + "-1.bin"
		if got := fileNames(t, a, id); !slices.Equal(got, []string{want}) {
			t.Errorf("names %q, want %q", got, want)
		}
	})
}

func TestOrdinaryFileRecord(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p := textFile(t, "shot.png", "text that is no picture")
		rec := attach(t, a, id, p)[0]
		if rec.Format != "" || rec.Width != 0 || rec.Height != 0 || rec.Name != "shot.png" || rec.Bytes != len(p.Data) {
			t.Errorf("record %+v", rec)
		}
		files, _, err := a.Files(id, nil)
		if err != nil || len(files) != 1 || string(files[0].Data) != string(p.Data) || files[0].Name != "shot.png" {
			t.Errorf("Files = %+v, %v", files, err)
		}
	})
}

func TestRenameKeepsEnding(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		attach(t, a, id, textFile(t, "crash.log", "a"), textFile(t, "Makefile", "b"))
		for _, tc := range []struct {
			number     int
			name, want string
		}{
			{1, "login", "login.log"},
			{1, "login.txt", "login.txt"},
			{2, "x", "x"},
		} {
			if _, err := a.RenameFile(id, tc.number, tc.name); err != nil {
				t.Fatal(err)
			}
			if got := a.Board().Tasks[id].Files[tc.number-1].Name; got != tc.want {
				t.Errorf("renamed to %q: %q, want %q", tc.name, got, tc.want)
			}
		}
	})
}

func TestFilesGivesALargeOrdinaryFile(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		text := strings.Repeat("x", attachment.MaxFile)
		attach(t, a, id, textFile(t, "big.log", text))
		files, missing, err := a.Files(id, nil)
		if err != nil || len(missing) != 0 || len(files) != 1 || string(files[0].Data) != text {
			t.Errorf("Files = %d files, missing %v, %v", len(files), missing, err)
		}
	})
}

// Only an image, by its record and by its content, has a format to be shown with.
func TestFilesFormatNeedsRecordAndContent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })
	pic := testPicture(t, "a.png", 1)
	over := writeBlob(t, dir, string(pic.Data)+"ordinary")
	text := writeBlob(t, dir, "just text")
	for _, h := range []string{over, text} {
		gitIn(t, dir, "update-ref", fileRef(h), h)
	}
	ordinary := strangeFile(2, over, "b.png")
	ordinary.Format, ordinary.Width, ordinary.Height = "", 0, 0
	setRawLabels(t, dir, id, []string{strangeFile(3, text, "c.png").Label(), ordinary.Label()}, nil)
	withApp(t, dir, func(a *app.App) {
		attach(t, a, id, pic, textFile(t, "notes.txt", "hello"))
		files, missing, err := a.Files(id, nil)
		if err != nil || len(missing) != 0 || len(files) != 4 {
			t.Fatalf("Files = %d files, missing %v, %v", len(files), missing, err)
		}
		want := map[string]string{"b.png": "", "c.png": "", "a.png": "png", "notes.txt": ""}
		for _, f := range files {
			if f.Format != want[f.Name] || f.IsImage() != (want[f.Name] != "") {
				t.Errorf("%s: format %q, want %q", f.Name, f.Format, want[f.Name])
			}
		}
	})
}

func TestUniqueNameWithAKelvinSign(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		name := "\u212a.TAR.gz" // the Kelvin sign is 3 bytes, and lower case k is 1
		attach(t, a, id, textFile(t, name, "1"), textFile(t, name, "2"))
		want := []string{name, "\u212a-2.TAR.gz"}
		if got := fileNames(t, a, id); !slices.Equal(got, want) {
			t.Errorf("names %q, want %q", got, want)
		}
	})
}

func TestRenameEndingRuleIsSafeNames(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		attach(t, a, id, textFile(t, "notes."+strings.Repeat("e", 20), "a")) // too long to be an ending
		if _, err := a.RenameFile(id, 1, "x"); err != nil {
			t.Fatal(err)
		}
		if got := a.Board().Tasks[id].Files[0].Name; got != "x" {
			t.Errorf("old name has no ending: got %q", got)
		}
	})
}

func TestReplaceWithItself(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p := testPicture(t, "shot.png", 1)
		old := attach(t, a, id, p)[0]
		replace := func(p attachment.Prepared) (task.File, bool) {
			t.Helper()
			got, changed, err := a.ReplaceFile(id, 1, p)
			if err != nil {
				t.Fatalf("ReplaceFile: %v", err)
			}
			return got, changed
		}

		// The same content under the same name, given or kept: nothing is written.
		tip := boardTip(t, dir)
		for _, same := range []attachment.Prepared{p, testPicture(t, "", 1)} {
			if got, changed := replace(same); changed || got != old {
				t.Errorf("replaced by itself: %+v, %v; want %+v, false", got, changed, old)
			}
		}
		if got := boardTip(t, dir); got != tip {
			t.Error("replacing a file by itself wrote to the board")
		}

		// A name that is the same once it is made safe is the same.
		if _, changed := replace(testPicture(t, "../shot.png", 1)); changed {
			t.Error("a name the same after SafeName counts as new")
		}

		// A new name for the same content renames the record and keeps its time.
		got, changed := replace(testPicture(t, "other.png", 1))
		if !changed || got.Name != "other.png" || got.Hash != old.Hash || !got.Added.Equal(old.Added) {
			t.Errorf("renamed by replacing: %+v, %v", got, changed)
		}
		wantFiles(t, a, id, "1 other.png")

		// The data is not here: it is stored, and the board stays as it is.
		cmd := exec.Command("git", "update-ref", "-d", fileRef(old.Hash))
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		tip = boardTip(t, dir)
		if got, changed := replace(testPicture(t, "other.png", 1)); changed || got.Hash != old.Hash {
			t.Errorf("replaced with the data away: %+v, %v", got, changed)
		}
		if !fileHeld(t, dir, old.Hash) {
			t.Error("the data was not stored again")
		}
		if got := boardTip(t, dir); got != tip {
			t.Error("storing the data again wrote to the board")
		}
	})
}
