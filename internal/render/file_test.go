package render_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// specFiles is the example of the files' spec.
func specFiles() []task.File {
	at := func(minute int) time.Time { return time.Date(2026, 12, 30, 14, minute, 0, 0, time.Local) }
	return []task.File{
		{Number: 1, Name: "login-overlap.png", Format: "png", Width: 1760, Height: 1067, Bytes: 83 << 10, Added: at(2)},
		{Number: 2, Format: "png", Width: 1338, Height: 467, Bytes: 31 << 10, Added: at(5)},
		{Number: 3, Name: "old.png", Hash: "c", Format: "png", Width: 9000, Height: 9000, Bytes: 999 << 10, Added: at(0)},
	}
}

// cleanUp marks the file as cleaned up on 2026-12-31.
func cleanUp(t *task.Task, f task.File) {
	t.Cleaned = append(t.Cleaned, task.CleanedMark{Hash: f.Hash, Added: f.Added, When: time.Date(2026, 12, 31, 9, 0, 0, 0, time.Local)})
}

func TestDetailFiles(t *testing.T) {
	t.Parallel()

	b := board(t, viewSpecs()...)
	ad7 := mustResolve(t, b, "ad7")
	if got := render.Detail(b, ad7, render.Options{}); strings.Contains(got, "Files:") {
		t.Errorf("a section without files:\n%s", got)
	}

	ad7.Files = specFiles()
	ad7.Files[1] = task.File{Number: 2, Hash: "b", Name: "crash.log", Bytes: 620 << 10, Added: ad7.Files[1].Added}
	cleanUp(ad7, ad7.Files[2])
	want := `
Labels: crypto, security

Files:
  1  login-overlap.png  1760x1067   83 KB  2026-12-30 14:02
  2  crash.log                     620 KB  2026-12-30 14:05
  3  old.png            cleaned up 2026-12-31

Subtasks:
`
	if got := render.Detail(b, ad7, render.Options{}); !strings.Contains(got, want) {
		t.Errorf("got:\n%s\nwant in it:\n%s", got, want)
	}

	ad7.Files = specFiles()[:1]
	ad7.Files[0].Name = "a\x1b[31m\nb.png"
	got := render.Detail(b, ad7, render.Options{}) // no state: all are here
	if !strings.Contains(got, "\n  1  a[31mb.png  1760x1067  83 KB  2026-12-30 14:02\n") {
		t.Errorf("a name with control characters:\n%q", got)
	}
}

func TestFileLines(t *testing.T) {
	t.Parallel()

	files := specFiles()
	files[0].Number, files[0].Name = 10, "画面.png" // two cells a character
	files[1].Name, files[1].Bytes = "b.png", 5<<10
	away := func(im task.File) task.FileState {
		if im.Number == 3 {
			return task.FileAway
		}
		return task.FileHere
	}
	want := []string{
		"10  画面.png  1760x1067  83 KB  2026-12-30 14:02",
		" 2  b.png     1338x467    5 KB  2026-12-30 14:05",
		" 3  old.png   not on this machine; tasker sync gets it if the remote still has it",
	}
	if got := render.FileLines(&task.Task{Files: files}, away, render.NewStyles(false)); !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	want = []string{"2  1338x467  31 KB  2026-12-30 14:05"}
	if got := render.FileLines(&task.Task{Files: specFiles()[1:2]}, nil, render.NewStyles(false)); !slices.Equal(got, want) {
		t.Errorf("without a name: %q, want %q", got, want)
	}
}

// Any other file has no size in pixels; without a picture there is no column
// for it.
func TestFileLinesOfOtherFiles(t *testing.T) {
	t.Parallel()

	files := specFiles()
	files[0].Hash = "a"
	files[1] = task.File{Number: 2, Hash: "b", Name: "crash.log", Bytes: 620 << 10, Added: files[1].Added}
	tk := &task.Task{Files: files}
	cleanUp(tk, files[2])
	check := func(want ...string) {
		t.Helper()
		if got := render.FileLines(tk, nil, render.NewStyles(false)); !slices.Equal(got, want) {
			t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	check(
		"1  login-overlap.png  1760x1067   83 KB  2026-12-30 14:02",
		"2  crash.log                     620 KB  2026-12-30 14:05",
		"3  old.png            cleaned up 2026-12-31",
	)
	tk.Files = files[1:]
	check(
		"2  crash.log  620 KB  2026-12-30 14:05",
		"3  old.png    cleaned up 2026-12-31",
	)
	cleanUp(tk, files[1])
	check(
		"2  crash.log  cleaned up 2026-12-31",
		"3  old.png    cleaned up 2026-12-31",
	)
}

// The colours of a file's line: the number to type is a ref's blue, the name
// plain and the rest dimmed.
func TestDetailColoursLabelsAndFiles(t *testing.T) {
	t.Parallel()

	b := board(t, viewSpecs()...)
	ad7 := mustResolve(t, b, "ad7")
	ad7.Files = specFiles()
	cleanUp(ad7, ad7.Files[2])
	st := render.NewStyles(true)
	got := render.Detail(b, ad7, render.Options{Color: true})
	for _, want := range []string{
		"\n" + st.Section("Labels:") + " " + st.Label("crypto")("crypto") + ", " + st.Label("security")("security") + "\n",
		"\n  " + st.Ref("1") + "  login-overlap.png  " + st.Count("1760x1067  83 KB  2026-12-30 14:02") + "\n",
		"\n  " + st.Ref("3") + "  old.png            " + st.Count("cleaned up 2026-12-31") + "\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("got:\n%q\nwant in it:\n%q", got, want)
		}
	}
	if plain := render.Detail(b, ad7, render.Options{}); stripANSI(got) != plain {
		t.Errorf("without its colours:\n%s\nwant:\n%s", stripANSI(got), plain)
	}
}

// A narrow reader gets the names cut, so that each file stays on one line.
func TestFileLinesIn(t *testing.T) {
	t.Parallel()

	files := specFiles()
	tk := &task.Task{Files: files}
	away := func(f task.File) task.FileState {
		if f.Number == 3 {
			return task.FileAway
		}
		return task.FileHere
	}
	allAway := func(task.File) task.FileState { return task.FileAway }
	files[1].Name = "b.png"
	reason := "not on this machine; tasker sync gets it if the remote still has it"
	for name, c := range map[string]struct {
		w     int
		state func(task.File) task.FileState
		want  []string
	}{
		"room for all": {57, away, []string{
			"1  login-overlap.png  1760x1067  83 KB  2026-12-30 14:02",
			"2  b.png              1338x467   31 KB  2026-12-30 14:05",
			"3  old.png            " + reason}},
		"a name cut": {46, away, []string{
			"1  login-…  1760x1067  83 KB  2026-12-30 14:02",
			"2  b.png    1338x467   31 KB  2026-12-30 14:05",
			"3  old.png  " + reason}},
		"no room": {20, away, []string{
			"1  log…  1760x1067  83 KB  2026-12-30 14:02",
			"2  b.p…  1338x467   31 KB  2026-12-30 14:05",
			"3  old…  " + reason}},
		"none is here": {20, allAway, []string{
			"1  login-overlap.png  " + reason,
			"2  b.png              " + reason,
			"3  old.png            " + reason}},
	} {
		if got := render.FileLinesIn(tk, c.state, render.NewStyles(false), c.w); !slices.Equal(got, c.want) {
			t.Errorf("%s: got:\n%s\nwant:\n%s", name, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
	if files[0].Name != "login-overlap.png" {
		t.Errorf("the task's file is renamed: %q", files[0].Name)
	}
}
