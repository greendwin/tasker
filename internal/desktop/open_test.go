package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/task"
)

const (
	pngData  = "\x89PNG\r\n\x1a\n..."
	jpegData = "\xff\xd8\xff..."
	gifData  = "GIF89a..."
)

// openHost is fakeHost with a cache folder and a start that is recorded too.
func openHost(t *testing.T, goos string, tools []string) (h host, cache string, calls *[]call) {
	t.Helper()
	h, calls = fakeHost(goos, map[string]string{"DISPLAY": ":0"}, tools, func(argv []string) ([]byte, int, error) {
		return []byte(`\\wsl.localhost\d` + strings.ReplaceAll(argv[len(argv)-1], "/", `\`) + "\n"), 0, nil
	})
	cache = t.TempDir()
	h.cacheDir = func() (string, error) { return cache, nil }
	h.start = func(argv ...string) error {
		*calls = append(*calls, call{argv})
		return nil
	}
	return h, cache, calls
}

func imageFile(number int, data string) task.FileContent {
	f := task.FileContent{File: task.File{Number: number}, Name: "../evil & calc.exe", Data: []byte(data)}
	if format, ok := picture.Sniff(f.Data); ok {
		f.Format = string(format)
	}
	return f
}

func TestOpenFiles(t *testing.T) {
	t.Parallel()

	const explorer = "/mnt/c/Windows/explorer.exe"
	windowsPath := func(path string) string { return `\\wsl.localhost\d` + strings.ReplaceAll(path, "/", `\`) }
	for _, c := range []struct {
		name, goos string
		wsl        bool
		tools      []string
		want       func(path string) [][]string
	}{
		{"windows", "windows", false, []string{"rundll32"}, func(p string) [][]string {
			return [][]string{{"rundll32", "url.dll,FileProtocolHandler", p}}
		}},
		{"wslview", "linux", true, []string{"wslview", "explorer.exe", "xdg-open"}, func(p string) [][]string {
			return [][]string{{"wslview", p}}
		}},
		{"explorer", "linux", true, []string{"explorer.exe", "xdg-open"}, func(p string) [][]string {
			return [][]string{{"wslpath", "-w", p}, {"explorer.exe", windowsPath(p)}}
		}},
		{"explorer by its full path", "linux", true, []string{explorer}, func(p string) [][]string {
			return [][]string{{"wslpath", "-w", p}, {explorer, windowsPath(p)}}
		}},
		{"macOS", "darwin", false, []string{"open"}, func(p string) [][]string {
			return [][]string{{"open", p}}
		}},
		{"linux", "linux", false, []string{"xdg-open"}, func(p string) [][]string {
			return [][]string{{"xdg-open", p}}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h, cache, calls := openHost(t, c.goos, c.tools)
			h.wsl = c.wsl
			if err := h.openFiles([]task.FileContent{imageFile(1, pngData), imageFile(2, jpegData), imageFile(10, gifData)}); err != nil {
				t.Fatal(err)
			}

			folders, err := filepath.Glob(filepath.Join(cache, "tasker", "open", "*"))
			if err != nil || len(folders) != 1 {
				t.Fatalf("folders = %q, %v; want one", folders, err)
			}
			var want []string
			// The names are tasker's own, whatever the board calls the images.
			for _, f := range []struct{ name, data string }{{"1.png", pngData}, {"2.jpg", jpegData}, {"10.gif", gifData}} {
				path := filepath.Join(folders[0], f.name)
				if got, err := os.ReadFile(path); err != nil || string(got) != f.data {
					t.Errorf("%s holds %q, %v", f.name, got, err)
				}
				for _, argv := range c.want(path) {
					want = append(want, strings.Join(argv, "|"))
				}
			}
			var got []string
			for _, c := range *calls {
				got = append(got, strings.Join(c.argv, "|"))
			}
			if !slices.Equal(got, want) {
				t.Errorf("ran\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

func TestOpenFilesWithoutAViewer(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		wsl  bool
		env  map[string]string
	}{
		{"no tool", false, map[string]string{"DISPLAY": ":0"}},
		{"no display", false, nil}, // xdg-open is there, and would fail unseen
		{"wsl", true, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var tools []string
			if c.name == "no display" {
				tools = []string{"xdg-open"}
			}
			h, cache, calls := openHost(t, "linux", tools)
			h.wsl = c.wsl
			h.getenv = func(k string) string { return c.env[k] }
			err := h.openFiles([]task.FileContent{imageFile(1, pngData)})
			if err == nil || !strings.Contains(err.Error(), "--save") {
				t.Errorf("got %v, want an error that suggests --save", err)
			}
			if left, _ := os.ReadDir(cache); len(left) != 0 || len(*calls) != 0 {
				t.Errorf("wrote %v, ran %v", left, *calls)
			}
		})
	}
}

// Data that is no image is not handed to the system, nor are the images
// beside it.
func TestOpenFilesRefusesOtherContent(t *testing.T) {
	t.Parallel()
	h, cache, calls := openHost(t, "linux", []string{"xdg-open"})
	err := h.openFiles([]task.FileContent{imageFile(1, pngData), imageFile(2, "MZ...")})
	if err == nil || !strings.Contains(err.Error(), "file 2") {
		t.Errorf("got %v, want an error that names image 2", err)
	}
	if left, _ := os.ReadDir(cache); len(left) != 0 || len(*calls) != 0 {
		t.Errorf("wrote %v, ran %v", left, *calls)
	}
}

// Opening needs the record and the content to say image.
func TestOpenFilesRefusesWhatTheRecordDoesNotCallAnImage(t *testing.T) {
	t.Parallel()
	ordinary := imageFile(2, pngData) // a PNG by content, an ordinary file by record
	ordinary.Format = ""
	for name, f := range map[string]task.FileContent{"ordinary over PNG": ordinary, "text": imageFile(2, "text")} {
		h, cache, calls := openHost(t, "linux", []string{"xdg-open"})
		err := h.openFiles([]task.FileContent{imageFile(1, pngData), f})
		if err == nil || err.Error() != "tasker: file 2 is not an image; it was not opened" {
			t.Errorf("%s: got %v", name, err)
		}
		if left, _ := os.ReadDir(cache); len(left) != 0 || len(*calls) != 0 {
			t.Errorf("%s: wrote %v, ran %v", name, left, *calls)
		}
	}
	// A record that says image over text is no image either: the content is looked at too.
	lying := imageFile(3, "text")
	lying.Format = "png"
	h, _, _ := openHost(t, "linux", []string{"xdg-open"})
	if err := h.openFiles([]task.FileContent{lying}); err == nil {
		t.Error("opened text that the record calls a PNG")
	}
}

func TestOpenFilesReportsAFailedStart(t *testing.T) {
	t.Parallel()
	h, _, _ := openHost(t, "linux", []string{"xdg-open"})
	broken := errors.New("broken")
	h.start = func(...string) error { return broken }
	if err := h.openFiles([]task.FileContent{imageFile(1, pngData)}); !errors.Is(err, broken) {
		t.Errorf("got %v, want %v", err, broken)
	}

	h, _, _ = openHost(t, "linux", []string{"explorer.exe"})
	h.wsl = true
	h.run = func(context.Context, ...string) ([]byte, int, error) { return nil, 1, nil }
	if err := h.openFiles([]task.FileContent{imageFile(1, pngData)}); err == nil {
		t.Error("no error although wslpath failed")
	}
}

func TestOpenFilesRemovesOldFolders(t *testing.T) {
	t.Parallel()
	h, cache, _ := openHost(t, "linux", []string{"xdg-open"})
	folder := func(age time.Duration, parts ...string) string {
		path := filepath.Join(append([]string{cache}, parts...)...)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "1.png"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		return path
	}
	old := folder(25*time.Hour, "tasker", "open", "old")
	recent := folder(23*time.Hour, "tasker", "open", "recent")
	other := folder(48*time.Hour, "other")

	if err := h.openFiles([]task.FileContent{imageFile(1, pngData)}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old folder is still there: %v", err)
	}
	for _, path := range []string{recent, other} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("a folder to keep is gone: %v", err)
		}
	}
}

// The viewer stays open as long as the user looks at the image.
func TestStartCommandDoesNotWait(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	if err := startCommand(self, "-test.run=^TestSleepHelper$", "nap"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > napTime {
		t.Errorf("starting took %v", took)
	}
	if err := startCommand("tasker-no-such-tool"); err == nil {
		t.Error("no error for a program that is not there")
	}
	if runtime.GOOS == "windows" {
		time.Sleep(napTime + time.Second) // Windows cannot delete a program that runs
	}
}
