// Package desktop reaches the parts of the user's desktop that a terminal
// program cannot see itself, such as the clipboard, with the tools each system
// already has and without cgo.
package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// ErrNoImage is returned when the clipboard can be read but holds no image.
var ErrNoImage = errors.New("tasker: the clipboard holds no image")

// NoClipboardError means there is no way to read the clipboard here. Hint names
// the tool to install, or says to attach a file.
type NoClipboardError struct{ Hint string }

func (e *NoClipboardError) Error() string {
	return "tasker: cannot read the clipboard: " + e.Hint
}

// powershellScript exits 3 when the clipboard holds no image, so that case is
// told apart from a failure.
const powershellScript = `Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
if (-not [System.Windows.Forms.Clipboard]::ContainsImage()) { exit 3 }
$img = [System.Windows.Forms.Clipboard]::GetImage()
$ms = New-Object System.IO.MemoryStream
$img.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png)
[Console]::Out.Write([Convert]::ToBase64String($ms.ToArray()))`

// wslPowershell is where Windows keeps PowerShell, for a WSL whose PATH does
// not include Windows's.
const wslPowershell = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"

// ReadImage returns the image on the system clipboard, as PNG where the system
// converts it.
func ReadImage(ctx context.Context) ([]byte, error) {
	return system().readImage(ctx)
}

// host is what this package depends on, so that every system is tested on any.
type host struct {
	goos     string
	wsl      bool
	getenv   func(string) string
	lookPath func(string) (string, error)
	// run waits for the program, start does not.
	run      func(ctx context.Context, argv ...string) (stdout []byte, exit int, err error)
	start    func(argv ...string) error
	cacheDir func() (string, error)
}

// system is the host tasker runs on.
func system() host {
	return host{
		goos:     runtime.GOOS,
		wsl:      runtime.GOOS == "linux" && isWSL(osRelease),
		getenv:   os.Getenv,
		lookPath: exec.LookPath,
		run:      runCommand,
		start:    startCommand,
		cacheDir: os.UserCacheDir,
	}
}

func (h host) readImage(ctx context.Context) ([]byte, error) {
	switch {
	case h.goos == "windows" || h.wsl:
		return h.readWindows(ctx)
	case h.goos == "darwin":
		return h.readMac(ctx)
	default:
		return h.readLinux(ctx)
	}
}

func (h host) readWindows(ctx context.Context) ([]byte, error) {
	ps := "powershell.exe"
	if _, err := h.lookPath(ps); err != nil && h.wsl {
		ps = wslPowershell
	}
	out, exit, err := h.run(ctx, ps, "-NoProfile", "-NonInteractive", "-STA", "-Command", powershellScript)
	if err != nil {
		return nil, withoutTool("PowerShell", err)
	}
	switch exit {
	case 0:
	case 3:
		return nil, ErrNoImage
	default:
		return nil, fmt.Errorf("tasker: reading the clipboard: powershell exited with %d", exit)
	}
	img, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if err != nil {
		return nil, fmt.Errorf("tasker: reading the clipboard: %w", err)
	}
	if len(img) == 0 {
		return nil, ErrNoImage
	}
	return img, nil
}

func (h host) readMac(ctx context.Context) ([]byte, error) {
	out, exit, err := h.run(ctx, "osascript", "-e", "the clipboard as «class PNGf»")
	if err != nil {
		return nil, withoutTool("osascript", err)
	}
	if exit != 0 {
		return nil, ErrNoImage
	}
	// osascript prints the data as «data PNGf<hex>».
	s := strings.TrimSpace(string(out))
	s, ok := strings.CutPrefix(s, "«data PNGf")
	s, ok2 := strings.CutSuffix(s, "»")
	if !ok || !ok2 {
		return nil, ErrNoImage
	}
	img, err := hex.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("tasker: reading the clipboard: %w", err)
	}
	if len(img) == 0 {
		return nil, ErrNoImage
	}
	return img, nil
}

// withoutTool is err, from running the tool that reads the clipboard, or a
// NoClipboardError when that tool is not there.
func withoutTool(tool string, err error) error {
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return &NoClipboardError{Hint: tool + " was not found; attach a file instead"}
	}
	return err
}

func (h host) readLinux(ctx context.Context) ([]byte, error) {
	var tool string
	var list, paste []string
	switch {
	case h.getenv("WAYLAND_DISPLAY") != "":
		tool = "wl-paste"
		list = []string{tool, "--list-types"}
		paste = []string{tool, "--no-newline", "--type", "image/png"}
	case h.getenv("DISPLAY") != "":
		tool = "xclip"
		list = []string{tool, "-selection", "clipboard", "-t", "TARGETS", "-o"}
		paste = []string{tool, "-selection", "clipboard", "-t", "image/png", "-o"}
	default:
		return nil, &NoClipboardError{Hint: "there is no display; attach a file instead"}
	}
	if _, err := h.lookPath(tool); err != nil {
		pkg := map[string]string{"wl-paste": "wl-clipboard", "xclip": "xclip"}[tool]
		return nil, &NoClipboardError{Hint: fmt.Sprintf("install %s, or attach a file instead", pkg)}
	}

	// Asking for a type the clipboard lacks may hang or fail unclearly, so the
	// types are checked first.
	out, exit, err := h.run(ctx, list...)
	if err != nil {
		return nil, err
	}
	if exit != 0 || !hasLine(out, "image/png") {
		return nil, ErrNoImage
	}
	img, exit, err := h.run(ctx, paste...)
	if err != nil {
		return nil, err
	}
	if exit != 0 || len(img) == 0 {
		return nil, ErrNoImage
	}
	return img, nil
}

func hasLine(b []byte, want string) bool {
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == want {
			return true
		}
	}
	return false
}

// runCommand runs argv without a shell. A program that ran and failed gives its
// exit code and no error; one that could not run gives the error, and one that
// was stopped because ctx ended gives that of ctx.
func runCommand(ctx context.Context, argv ...string) ([]byte, int, error) {
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout = &out
	err := cmd.Run()
	if err != nil && ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out.Bytes(), ee.ExitCode(), nil
	}
	return out.Bytes(), 0, err
}
