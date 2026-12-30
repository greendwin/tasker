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
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

const imageDay = 24 * time.Hour

// testPicture is a small image; another shade is another image.
func testPicture(t *testing.T, name string, shade uint8) picture.Prepared {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	m.Set(0, 0, color.NRGBA{R: shade, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	return prepared(t, buf.Bytes(), name)
}

func testJPEG(t *testing.T, name string) picture.Prepared {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 3, 2)), nil); err != nil {
		t.Fatal(err)
	}
	return prepared(t, buf.Bytes(), name)
}

func prepared(t *testing.T, data []byte, name string) picture.Prepared {
	t.Helper()
	p, err := picture.Prepare(data, name, true)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func attach(t *testing.T, a *app.App, id string, imgs ...picture.Prepared) []task.Image {
	t.Helper()
	got, err := a.AttachImages(id, imgs)
	if err != nil {
		t.Fatalf("AttachImages: %v", err)
	}
	if len(got) != len(imgs) {
		t.Fatalf("AttachImages = %d images, want %d", len(got), len(imgs))
	}
	return got
}

// wantImages checks the images on the board, written "<number> <name>".
func wantImages(t *testing.T, a *app.App, id string, want ...string) {
	t.Helper()
	var got []string
	for _, im := range a.Board().Tasks[id].Images {
		got = append(got, strings.TrimSpace(strconv.Itoa(im.Number)+" "+im.Name))
	}
	if !slices.Equal(got, want) {
		t.Errorf("images = %q, want %q", got, want)
	}
}

func imageRef(hash string) string { return "refs/tasker/images/" + hash }

func imageHeld(t *testing.T, dir, hash string) bool {
	t.Helper()
	cmd := exec.Command("git", "for-each-ref", imageRef(hash))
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

func strangeImage(number int, hash, name string) task.Image {
	return task.Image{Number: number, Hash: hash, Width: 3, Height: 2, Bytes: 9, Added: time.Unix(5, 0), Name: name}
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
		if on := a.Board().Tasks[id].Images[0]; on != first {
			t.Errorf("returned %+v, the board has %+v", first, on)
		}
		remove := func(n int) {
			t.Helper()
			if gone, err := a.RemoveImages(id, []int{n, n}); err != nil || len(gone) != 1 || gone[0].Number != n {
				t.Fatalf("RemoveImages(%d) = %v, %v", n, gone, err)
			}
		}
		remove(2)
		attach(t, a, id, testPicture(t, "c.png", 3))
		wantImages(t, a, id, "1 a.png", "3 c.png")
		remove(3)
		attach(t, a, id, testPicture(t, "", 4))
		wantImages(t, a, id, "1 a.png", "4")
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
		wantImages(t, a, id, "1 a.png", "2 b.png")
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
		if _, err := a.AttachImages("nosuch", []picture.Prepared{p}); !errors.Is(err, task.ErrNotFound) {
			t.Errorf("AttachImages on no task: %v, want ErrNotFound", err)
		}
		var none *app.NoImageError
		if _, err := a.ReplaceImage(id, 4, p); !errors.As(err, &none) || none.Number != 4 {
			t.Errorf("ReplaceImage of no image: %v, want NoImageError", err)
		} else if want := "tasker: " + render.HeaderRef(a.Board().Tasks[id]) + " has no image 4"; err.Error() != want {
			t.Errorf("error %q, want %q", err, want)
		}
	})
	for _, key := range []string{"user.name", "user.email", "tasker.identity"} {
		gitConfigUnsetAll(t, dir, key)
	}
	withApp(t, dir, func(a *app.App) {
		if _, err := a.AttachImages(id, []picture.Prepared{p}); err == nil {
			t.Error("attached without an author")
		}
	})
	if hash := writeBlob(t, dir, string(p.Data)); imageHeld(t, dir, hash) {
		t.Error("the picture is held")
	}
}

// A number above the cap would not parse, so the image would be lost.
func TestAttachRefusesNumbersPastTheCap(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })
	setRawLabels(t, dir, id, []string{strangeImage(task.MaxImageNumber-1, strings.Repeat("a", 40), "far.png").Label()}, nil)
	withApp(t, dir, func(a *app.App) {
		tip := boardTip(t, dir)
		one, two := testPicture(t, "a.png", 1), testPicture(t, "b.png", 2)
		if _, err := a.AttachImages(id, []picture.Prepared{one, two}); err == nil {
			t.Error("two images attached, room for one")
		}
		if got := boardTip(t, dir); got != tip {
			t.Error("a refused attach wrote to the board")
		}
		if got := attach(t, a, id, one); got[0].Number != task.MaxImageNumber {
			t.Errorf("number %d, want the highest", got[0].Number)
		}
		if _, err := a.AttachImages(id, []picture.Prepared{two}); err == nil {
			t.Error("attached past the highest number")
		}
	})
}

func TestReplaceKeepsNumberAndName(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		old := attach(t, a, id, testPicture(t, "shot.png", 1), testPicture(t, "", 2))[0]
		replace := func(n int, p picture.Prepared, want string) {
			t.Helper()
			got, err := a.ReplaceImage(id, n, p)
			if err != nil {
				t.Fatalf("ReplaceImage: %v", err)
			}
			if got.Number != n || got.Name != want {
				t.Errorf("image %d %q, want %d %q", got.Number, got.Name, n, want)
			}
			if on, _ := a.Board().Tasks[id].ImageNumbered(n); on != got {
				t.Errorf("returned %+v, the board has %+v", got, on)
			}
			if got.Hash == old.Hash || !imageHeld(t, dir, got.Hash) {
				t.Errorf("hash %s: not a new image that is held", got.Hash)
			}
		}
		replace(1, testPicture(t, "", 3), "shot.png")
		replace(1, testJPEG(t, ""), "shot.jpg")
		replace(1, testPicture(t, "new.png", 4), "new.png")
		replace(2, testPicture(t, "", 5), "")
		wantImages(t, a, id, "1 new.png", "2")
	})
}

func TestRenameImage(t *testing.T) {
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
			changed, err := a.RenameImage(id, tc.number, tc.name)
			if err != nil || changed != tc.changed {
				t.Errorf("RenameImage(%d, %q) = %v, %v; want %v", tc.number, tc.name, changed, err, tc.changed)
			}
			want := before[tc.number-1]
			want.Name = tc.want
			if got, _ := a.Board().Tasks[id].ImageNumbered(tc.number); got != want {
				t.Errorf("after %q: %+v, want %+v", tc.name, got, want)
			}
		}
		for _, bad := range []string{"", "../", " .. "} {
			if _, err := a.RenameImage(id, 1, bad); err == nil {
				t.Errorf("RenameImage(%q) succeeded", bad)
			}
		}
		var none *app.NoImageError
		if _, err := a.RenameImage(id, 9, "z"); !errors.As(err, &none) {
			t.Errorf("RenameImage of no image: %v, want NoImageError", err)
		}

		// Without the data the old name tells the format.
		gitIn(t, dir, "update-ref", "-d", imageRef(before[1].Hash))
		if _, err := a.RenameImage(id, 2, "z"); err != nil {
			t.Fatal(err)
		}
		wantImages(t, a, id, "1 x.png", "2 z.jpg")
	})
}

func TestRemoveImagesChecksFirst(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		attach(t, a, id, testPicture(t, "a.png", 1), testPicture(t, "b.png", 2))
		var none *app.NoImageError
		if _, err := a.RemoveImages(id, []int{1, 9}); !errors.As(err, &none) || none.Number != 9 {
			t.Errorf("err = %v, want NoImageError for 9", err)
		}
		wantImages(t, a, id, "1 a.png", "2 b.png")

		before := testrepo.WriteCount(t, dir, id)
		if gone, err := a.RemoveImages(id, []int{2, 1}); err != nil || len(gone) != 2 {
			t.Fatalf("RemoveImages = %v, %v", gone, err)
		}
		wantImages(t, a, id)
		if got := testrepo.WriteCount(t, dir, id) - before; got != 1 {
			t.Errorf("%d writes, want 1", got)
		}
	})
}

// A record another program wrote may be spelled in a way tasker's own is not.
func TestRemoveImageSpelledOtherwise(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })
	own := strangeImage(1, strings.Repeat("a", 40), "a b.png").Label()
	other := strings.Replace(own, "a%20b", "%61%20b", 1)
	if other == own {
		t.Fatal("the label is not spelled otherwise")
	}
	setRawLabels(t, dir, id, []string{other}, nil)
	withApp(t, dir, func(a *app.App) {
		wantImages(t, a, id, "1 a b.png")
		if _, err := a.RemoveImages(id, []int{1}); err != nil {
			t.Fatal(err)
		}
		wantImages(t, a, id)
	})
}

func TestImageFilesNames(t *testing.T) {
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
			files, missing, err := a.ImageFiles(id, numbers)
			if err != nil || len(missing) != 0 {
				t.Fatalf("ImageFiles = missing %v, %v", missing, err)
			}
			var got []string
			for _, f := range files {
				got = append(got, f.Name)
				if len(f.Data) != f.Image.Bytes {
					t.Errorf("%s: %d bytes, want %d", f.Name, len(f.Data), f.Image.Bytes)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("names %q, want %q", got, want)
			}
		}
		tk := a.Board().Tasks[id]
		check(nil, "shot.png", "Shot-2.PNG", "shot-2-2.png", tk.Alias+"-"+id[:7]+"-4.png")
		check([]int{2, 2}, "Shot.PNG")

		var none *app.NoImageError
		if _, _, err := a.ImageFiles(id, []int{1, 7}); !errors.As(err, &none) || none.Number != 7 {
			t.Errorf("err = %v, want NoImageError for 7", err)
		}

		// The names of a record from elsewhere are cleaned, and the ending is
		// that of the content.
		evil, bad := tk.Images[0], tk.Images[0]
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

// A ticket from another board can name any file of this repository, and a ref
// can hold one that is no picture. Neither may be read out.
func TestImageFilesGivesOnlyPictures(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })
	p := testPicture(t, "a.png", 1)
	unheld := writeBlob(t, dir, string(p.Data))
	noPicture := writeBlob(t, dir, "secret")
	gitIn(t, dir, "update-ref", imageRef(noPicture), noPicture)
	setRawLabels(t, dir, id, []string{
		strangeImage(1, unheld, "a.png").Label(),
		strangeImage(2, noPicture, "b.png").Label(),
		strangeImage(3, strings.Repeat("a", 40), "c.png").Label(),
	}, nil)

	withApp(t, dir, func(a *app.App) {
		attach(t, a, id, testPicture(t, "d.png", 2))
		files, missing, err := a.ImageFiles(id, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 1 || files[0].Name != "d.png" {
			t.Errorf("files = %+v, want only d.png", files)
		}
		if len(missing) != 3 {
			t.Fatalf("missing = %+v, want 3", missing)
		}
		for i, m := range missing {
			if m.Image.Number != i+1 || m.State != task.ImageAway {
				t.Errorf("missing %d: image %d, state %v, want away", i, m.Image.Number, m.State)
			}
		}
		if _, err := a.RenameImage(id, 1, "z"); err != nil {
			t.Fatal(err)
		}
		if imageHeld(t, dir, unheld) {
			t.Error("a file a ticket names became a held image")
		}
	})
}

// A failed hold is told, but the image is on the ticket all the same.
func TestAttachReportsAFailedHold(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		p := testPicture(t, "a.png", 1)
		ref, other := imageRef(writeBlob(t, dir, string(p.Data))), writeBlob(t, dir, "other")
		a.SetImageLabelsForTest(func(write func() error) error {
			gitIn(t, dir, "update-ref", ref, other)
			return write()
		})
		got, err := a.AttachImages(id, []picture.Prepared{p})
		if err == nil || len(got) != 1 {
			t.Errorf("AttachImages = %v, %v; want the image and an error", got, err)
		}
		wantImages(t, a, id, "1 a.png")
	})
}

func TestAttachReadBackFailureReportsTheImages(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		a.SetReloadForTest(func(func() error) error { return errDiskFull })
		got, err := a.AttachImages(id, []picture.Prepared{testPicture(t, "a.png", 1)})
		if !errors.Is(err, app.ErrReadBack) || len(got) != 1 {
			t.Errorf("AttachImages = %v, %v; want the image and ErrReadBack", got, err)
		}
	})
}

// Serial: it sets the time images age by.
func TestImageState(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		im := attach(t, a, id, testPicture(t, "a.png", 1))[0]
		want := func(when string, state task.ImageState) {
			t.Helper()
			if got := a.ImageState(im); got != state {
				t.Errorf("%s: state %v, want %v", when, got, state)
			}
		}
		want("attached", task.ImageHere)
		gitIn(t, dir, "update-ref", "-d", imageRef(im.Hash))
		want("remembered", task.ImageHere)
		a.RefreshImages()
		want("refreshed", task.ImageAway)
		if never := strangeImage(9, strings.Repeat("a", 40), ""); a.ImageState(never) != task.ImageAway {
			t.Error("an image no board named is not away")
		}

		if _, err := a.SetStatuses([]string{id}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
		want("closed today", task.ImageAway)
		app.SetImageNowForTest(t, time.Now().Add(15*imageDay))
		want("remembered", task.ImageAway)
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		want("closed 15 days", task.ImageRemoved)
		if _, missing, err := a.ImageFiles(id, nil); err != nil || len(missing) != 1 || missing[0].State != task.ImageRemoved {
			t.Errorf("ImageFiles = missing %+v, %v; want it removed", missing, err)
		}
	})
}

// Looking for the images of a task that are not here reads the board, so the
// first ask answers for all of them. Serial: it sets the time images age by.
func TestImageStateAsksOnceForATask(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id, other := mustCreate(t, a, "Task", ""), mustCreate(t, a, "Other", "")
		images := attach(t, a, id, testPicture(t, "a.png", 1), testPicture(t, "b.png", 2), testPicture(t, "c.png", 3))
		images = append(images, attach(t, a, other, testPicture(t, "d.png", 4))...)
		if _, err := a.SetStatuses([]string{id, other}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
		for _, im := range images[1:] {
			gitIn(t, dir, "update-ref", "-d", imageRef(im.Hash))
		}
		want := func(states ...task.ImageState) {
			t.Helper()
			for i, im := range images {
				if got := a.ImageState(im); got != states[i] {
					t.Errorf("%s: state %v, want %v", im.Name, got, states[i])
				}
			}
		}
		a.RefreshImages()
		if got := a.ImageState(images[1]); got != task.ImageAway {
			t.Errorf("closed today: state %v, want away", got)
		}
		// Asked on its own by now, an image would be told to be removed.
		app.SetImageNowForTest(t, time.Now().Add(15*imageDay))
		want(task.ImageHere, task.ImageAway, task.ImageAway, task.ImageRemoved)
		a.RefreshImages()
		want(task.ImageHere, task.ImageRemoved, task.ImageRemoved, task.ImageRemoved)
	})
}

// Serial: it sets the time images age by.
func TestAttachAgainKeepsTheImage(t *testing.T) {
	for _, dropped := range []bool{false, true} {
		dir := testrepo.New(t)
		withApp(t, dir, func(a *app.App) {
			closed, open := mustCreate(t, a, "Closed", ""), mustCreate(t, a, "Open", "")
			p := testPicture(t, "a.png", 1)
			hash := attach(t, a, closed, p)[0].Hash
			if _, err := a.SetStatuses([]string{closed}, task.StatusDone, false); err != nil {
				t.Fatal(err)
			}
			app.SetImageNowForTest(t, time.Now().Add(15*imageDay))
			if dropped {
				a.SetImageLabelsForTest(func(write func() error) error {
					gitIn(t, dir, "update-ref", "-d", imageRef(hash))
					return write()
				})
			}
			if again := attach(t, a, open, p)[0]; again.Hash != hash {
				t.Fatalf("hash %s, want %s", again.Hash, hash)
			}
			if !imageHeld(t, dir, hash) {
				t.Errorf("dropped meanwhile %v: the image is gone", dropped)
			}
		})
	}
}

// Serial: it sets the time images age by.
func TestAttachCleansWithoutARemote(t *testing.T) {
	for _, tc := range []struct{ remote, replace bool }{{false, false}, {false, true}, {true, false}} {
		dir := testrepo.New(t)
		if tc.remote {
			gitIn(t, dir, "remote", "add", "origin", t.TempDir())
		}
		withApp(t, dir, func(a *app.App) {
			closed, open := mustCreate(t, a, "Closed", ""), mustCreate(t, a, "Open", "")
			dead := attach(t, a, closed, testPicture(t, "a.png", 1))[0]
			live := attach(t, a, open, testPicture(t, "b.png", 2))[0]
			if _, err := a.SetStatuses([]string{closed}, task.StatusDone, false); err != nil {
				t.Fatal(err)
			}
			stray := writeBlob(t, dir, "never named")
			gitIn(t, dir, "update-ref", imageRef(stray), stray)

			app.SetImageNowForTest(t, time.Now().Add(15*imageDay))
			if tc.replace {
				if _, err := a.ReplaceImage(open, 1, testPicture(t, "", 3)); err != nil {
					t.Fatal(err)
				}
			} else {
				attach(t, a, open, testPicture(t, "c.png", 3))
				if !imageHeld(t, dir, live.Hash) {
					t.Errorf("%+v: a live image is gone", tc)
				}
			}
			if got := imageHeld(t, dir, dead.Hash); got != tc.remote {
				t.Errorf("%+v: the dead image is held: %v", tc, got)
			}
			if !imageHeld(t, dir, stray) {
				t.Errorf("%+v: an image no board named is gone", tc)
			}
		})
	}
}

// Another process may have changed the task since the board was loaded.
func TestImagesOnABoardThatMoved(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		attach(t, a, id, testPicture(t, "a.png", 1), testPicture(t, "b.png", 2))
		withApp(t, dir, func(other *app.App) {
			if _, err := other.RemoveImages(id, []int{1}); err != nil {
				t.Fatal(err)
			}
		})
		var none *app.NoImageError
		if got, err := a.RemoveImages(id, []int{1}); !errors.As(err, &none) || len(got) != 0 {
			t.Errorf("RemoveImages = %v, %v; want that there is no image 1", got, err)
		}

		withApp(t, dir, func(other *app.App) {
			if _, err := other.RemoveImages(id, []int{2}); err != nil {
				t.Fatal(err)
			}
		})
		if got, err := a.ReplaceImage(id, 2, testPicture(t, "c.png", 3)); !errors.As(err, &none) {
			t.Errorf("ReplaceImage = %v, %v; want that there is no image 2", got, err)
		}
		wantImages(t, a, id)
	})
}

// A sync elsewhere fetches an image without moving the board. Serial: it sets
// the time.
func TestImageStateFindsWhatASyncElsewhereFetched(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		now := time.Now()
		app.SetImageNowForTest(t, now)
		id := mustCreate(t, a, "Task", "")
		im := attach(t, a, id, testPicture(t, "a.png", 1))[0]
		gitIn(t, dir, "update-ref", "-d", imageRef(im.Hash))
		a.RefreshImages()
		if got := a.ImageState(im); got != task.ImageAway {
			t.Fatalf("state %v, want away", got)
		}
		gitIn(t, dir, "update-ref", imageRef(im.Hash), im.Hash)
		if got := a.ImageState(im); got != task.ImageAway {
			t.Errorf("at once: state %v, want the one remembered", got)
		}
		app.SetImageNowForTest(t, now.Add(6*time.Second))
		if got := a.ImageState(im); got != task.ImageHere {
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

// A view asks in the TUI's update loop, where a search of the board's history
// for each image would freeze it; and an image that stays away starts no git at
// every redraw. Serial: it sets the environment and the time.
func TestImageStateSearchesNoHistoryForAnOldTicket(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		im := attach(t, a, id, testPicture(t, "a.png", 1))[0]
		if _, err := a.SetStatuses([]string{id}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, "update-ref", "-d", imageRef(im.Hash))
		app.SetImageNowForTest(t, time.Now().Add(15*imageDay))
		a.RefreshImages()
		trace := gitTrace(t, func() {
			if got := a.ImageState(im); got != task.ImageRemoved {
				t.Errorf("state %v, want removed", got)
			}
		})
		if !strings.Contains(trace, "for-each-ref") || strings.Contains(trace, "-S"+im.Hash) {
			t.Errorf("want the refs listed and no history searched:\n%s", trace)
		}
		if trace := gitTrace(t, func() { a.ImageState(im) }); trace != "" {
			t.Errorf("the second ask ran git:\n%s", trace)
		}
	})
}

// Anyone who can write the remote decides how large what a sync fetches is.
// Serial: it sets the environment.
func TestImageFilesLeavesOutWhatIsTooLarge(t *testing.T) {
	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })
	p := testPicture(t, "a.png", 1)
	fits := writeBlob(t, dir, string(p.Data)+strings.Repeat("x", picture.MaxStored-len(p.Data)))
	large := writeBlob(t, dir, string(p.Data)+strings.Repeat("x", picture.MaxStored+1-len(p.Data)))
	for _, h := range []string{fits, large} {
		gitIn(t, dir, "update-ref", imageRef(h), h)
	}
	setRawLabels(t, dir, id, []string{strangeImage(1, fits, "a.png").Label(), strangeImage(2, large, "b.png").Label()}, nil)
	withApp(t, dir, func(a *app.App) {
		trace := gitTrace(t, func() {
			files, missing, err := a.ImageFiles(id, nil)
			if err != nil || len(files) != 1 || files[0].Image.Number != 1 {
				t.Fatalf("ImageFiles = %d files, %v; want image 1", len(files), err)
			}
			if len(missing) != 1 || missing[0].State != task.ImageTooLarge {
				t.Errorf("missing = %+v, want image 2 as too large", missing)
			}
		})
		if strings.Contains(trace, "cat-file blob "+large) {
			t.Errorf("the large one was read:\n%s", trace)
		}
	})
}

// ImageFiles looks anew, and what it finds is what a view shows from then on.
func TestImageFilesRefreshesTheStates(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "Task", "")
		im := attach(t, a, id, testPicture(t, "a.png", 1))[0]
		if got := a.ImageState(im); got != task.ImageHere {
			t.Fatalf("state %v, want here", got)
		}
		gitIn(t, dir, "update-ref", "-d", imageRef(im.Hash))
		if _, missing, err := a.ImageFiles(id, nil); err != nil || len(missing) != 1 {
			t.Fatalf("ImageFiles = missing %+v, %v; want the image", missing, err)
		}
		if got := a.ImageState(im); got != task.ImageAway {
			t.Errorf("state %v, want away", got)
		}
		gitIn(t, dir, "update-ref", imageRef(im.Hash), im.Hash)
		if files, _, err := a.ImageFiles(id, nil); err != nil || len(files) != 1 {
			t.Fatalf("ImageFiles = %d files, %v; want the image", len(files), err)
		}
		if got := a.ImageState(im); got != task.ImageHere {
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
		ref, other := imageRef(writeBlob(t, dir, string(p.Data))), writeBlob(t, dir, "other")
		a.SetImageLabelsForTest(func(write func() error) error {
			gitIn(t, dir, "update-ref", ref, other)
			return write()
		})
		a.SetReloadForTest(func(func() error) error { return errDiskFull })
		got, err := a.AttachImages(id, []picture.Prepared{p})
		if len(got) != 1 || !errors.Is(err, app.ErrReadBack) || !errors.Is(err, errDiskFull) || !strings.Contains(err.Error(), "its data may be lost") {
			t.Errorf("AttachImages = %v, %v; want the image and both failures", got, err)
		}
	})
}
