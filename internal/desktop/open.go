package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/task"
)

// openedKept is how long the files of an earlier open stay: a viewer may read
// its file again as long as it is open.
const openedKept = 24 * time.Hour

// wslExplorer is where Windows keeps its explorer, for a WSL whose PATH does
// not include Windows's.
const wslExplorer = "/mnt/c/Windows/explorer.exe"

var errNoViewer = errors.New("tasker: found nothing to open an image with here; " +
	"save it with tasker files <ref> --save instead")

// OpenFiles opens images in the system's viewer, one after another, and does
// not wait for it. The images may be someone else's: only data that is an image
// is opened, from a file tasker names itself, with the ending of its format.
func OpenFiles(files []task.FileContent) error { return system().openFiles(files) }

func (h host) openFiles(files []task.FileContent) error {
	names := make([]string, len(files))
	for i, f := range files {
		// The record and the content must both say image.
		format, ok := picture.Sniff(f.Data)
		if !f.IsImage() || !ok {
			return fmt.Errorf("tasker: file %d is not an image; it was not opened", f.File.Number)
		}
		names[i] = strconv.Itoa(f.File.Number) + format.Ending()
	}
	view, err := h.viewer()
	if err != nil {
		return err
	}
	cache, err := h.cacheDir()
	if err != nil {
		return fmt.Errorf("tasker: opening an image: %w", err)
	}
	opened := filepath.Join(cache, "tasker", "open")
	removeOld(opened)
	if err := os.MkdirAll(opened, 0o700); err != nil {
		return fmt.Errorf("tasker: opening an image: %w", err)
	}
	folder, err := os.MkdirTemp(opened, "")
	if err != nil {
		return fmt.Errorf("tasker: opening an image: %w", err)
	}
	for i, f := range files {
		path := filepath.Join(folder, names[i])
		if err := os.WriteFile(path, f.Data, 0o600); err != nil {
			return fmt.Errorf("tasker: opening an image: %w", err)
		}
		if err := view(path); err != nil {
			return fmt.Errorf("tasker: opening image %d: %w", f.File.Number, err)
		}
	}
	return nil
}

// viewer is what opens one file here, or errNoViewer.
func (h host) viewer() (func(path string) error, error) {
	with := func(argv ...string) (func(string) error, error) {
		if _, err := h.lookPath(argv[0]); err != nil {
			return nil, errNoViewer
		}
		return func(path string) error { return h.start(append(argv, path)...) }, nil
	}
	switch {
	case h.goos == "windows":
		return with("rundll32", "url.dll,FileProtocolHandler")
	case h.goos == "darwin":
		return with("open")
	case h.wsl:
		// Not wslview: it makes the path from WSL_DISTRO_NAME, which a session
		// that a service started lacks, and fails unseen.
		view, err := with("explorer.exe")
		if err != nil {
			view, err = with(wslExplorer)
		}
		if err != nil {
			return nil, err
		}
		return func(path string) error {
			path, err := h.windowsPath(path)
			if err != nil {
				return err
			}
			return view(path)
		}, nil
	case h.getenv("DISPLAY") == "" && h.getenv("WAYLAND_DISPLAY") == "":
		return nil, errNoViewer // xdg-open would fail unseen
	}
	return with("xdg-open")
}

// windowsPath is how Windows names a file of this WSL.
func (h host) windowsPath(path string) (string, error) {
	out, exit, err := h.run(context.Background(), "wslpath", "-w", path)
	if err != nil {
		return "", err
	}
	if exit != 0 {
		return "", fmt.Errorf("wslpath exited with %d", exit)
	}
	return strings.TrimSpace(string(out)), nil
}

// removeOld removes the folders of earlier opens. One that stays is tried again
// next time.
func removeOld(opened string) {
	folders, _ := os.ReadDir(opened)
	for _, f := range folders {
		if info, err := f.Info(); err == nil && time.Since(info.ModTime()) > openedKept {
			_ = os.RemoveAll(filepath.Join(opened, f.Name()))
		}
	}
}

// startCommand starts argv without a shell and leaves it running. How it ends
// is not told: explorer.exe fails even when it has opened the file.
func startCommand(argv ...string) error {
	cmd := exec.Command(argv[0], argv[1:]...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // or it stays as a zombie while the TUI runs
	return nil
}
