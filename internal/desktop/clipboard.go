// Package desktop reaches the parts of the user's desktop that a terminal
// program cannot see itself, such as the clipboard, with the tools each system
// already has and without cgo.
package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/greendwin/tasker/internal/render"
)

// Content is what the clipboard holds: the paths of files copied in a file
// manager, else an image.
type Content struct {
	Files []string
	Image []byte // as PNG where the system converts it
}

// The clipboard can be read, but holds nothing to attach.
var (
	ErrNothing = errors.New("tasker: the clipboard holds no file and no image")
	ErrText    = errors.New("tasker: the clipboard holds text, not a file or an image")
)

// NoClipboardError means there is no way to read the clipboard here. Hint names
// the tool to install, or says to attach a file.
type NoClipboardError struct{ Hint string }

func (e *NoClipboardError) Error() string {
	return "tasker: cannot read the clipboard: " + e.Hint
}

// powershellScript prints a line "files" and then each path, or else the image.
// All of it is base64, which every code page leaves alone. It exits 4 when the
// clipboard holds text and 3 when it holds nothing of use, so these are told
// apart from a failure. It has no double quotes, which would not arrive.
const powershellScript = `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
if ([System.Windows.Forms.Clipboard]::ContainsFileDropList()) {
  $files = @([System.Windows.Forms.Clipboard]::GetFileDropList())
  if ($files.Count -gt 0) {
    [Console]::Out.WriteLine('files')
    foreach ($f in $files) {
      [Console]::Out.WriteLine([Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes($f)))
    }
    exit 0
  }
}
if ([System.Windows.Forms.Clipboard]::ContainsImage()) {
  $img = [System.Windows.Forms.Clipboard]::GetImage()
  if ($null -ne $img) {
    $ms = New-Object System.IO.MemoryStream
    $img.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png)
    [Console]::Out.Write([Convert]::ToBase64String($ms.ToArray()))
    exit 0
  }
}
if ([System.Windows.Forms.Clipboard]::ContainsText()) { exit 4 }
exit 3`

// macFilesScript prints the paths of the copied files as a JSON array. Without
// files that is empty, or the word "text" when the clipboard holds text.
const macFilesScript = `ObjC.import('AppKit')
function run() {
  const board = $.NSPasteboard.generalPasteboard
  const urls = board.readObjectsForClassesOptions($([$.NSURL]), $())
  const files = []
  for (let i = 0; !urls.isNil() && i < urls.count; i++) {
    const url = urls.objectAtIndex(i)
    if (url.isFileURL) files.push(url.path.js)
  }
  const text = !board.availableTypeFromArray($(['public.utf8-plain-text'])).isNil()
  return JSON.stringify(files.length === 0 && text ? 'text' : files)
}`

// wslPowershell is where Windows keeps PowerShell, for a WSL whose PATH does
// not include Windows's.
const wslPowershell = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"

// ReadClipboard returns what the system clipboard holds. When that is neither
// files nor an image, the error is ErrText or ErrNothing.
func ReadClipboard(ctx context.Context) (Content, error) {
	return system().readClipboard(ctx)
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
	hostname func() (string, error)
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
		hostname: os.Hostname,
	}
}

func (h host) readClipboard(ctx context.Context) (Content, error) {
	switch {
	case h.goos == "windows" || h.wsl:
		return h.readWindows(ctx)
	case h.goos == "darwin":
		return h.readMac(ctx)
	default:
		return h.readLinux(ctx)
	}
}

// errAnswer means a tool answered in another way than it should. It does not
// quote the answer, which may be anything the user copied.
var errAnswer = errors.New("tasker: reading the clipboard: the answer was not understood")

func exited(tool string, exit int) error {
	return fmt.Errorf("tasker: reading the clipboard: %s exited with %d", tool, exit)
}

// nothing is the error for a clipboard without a file and an image.
func nothing(text bool) error {
	if text {
		return ErrText
	}
	return ErrNothing
}

func (h host) readWindows(ctx context.Context) (Content, error) {
	ps := "powershell.exe"
	if _, err := h.lookPath(ps); err != nil && h.wsl {
		ps = wslPowershell
	}
	out, exit, err := h.run(ctx, ps, "-NoProfile", "-NonInteractive", "-STA", "-Command", powershellScript)
	if err != nil {
		return Content{}, withoutTool("PowerShell", err)
	}
	switch exit {
	case 0:
	case 3, 4:
		return Content{}, nothing(exit == 4)
	default:
		return Content{}, exited("powershell", exit)
	}
	answer := strings.TrimSpace(string(out))
	if first, rest, _ := strings.Cut(answer, "\n"); strings.TrimSpace(first) == "files" {
		files, err := h.windowsFiles(ctx, rest)
		return Content{Files: files}, err
	}
	img, err := base64.StdEncoding.DecodeString(answer)
	if err != nil {
		return Content{}, fmt.Errorf("tasker: reading the clipboard: %w", err)
	}
	if len(img) == 0 {
		return Content{}, ErrNothing
	}
	return Content{Image: img}, nil
}

// windowsFiles is the paths that powershellScript printed, as this system names
// them.
func (h host) windowsFiles(ctx context.Context, lines string) ([]string, error) {
	var files []string
	for _, line := range strings.Split(lines, "\n") {
		b, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSuffix(line, "\r"))
		path := string(b)
		// Being a full path, it cannot be an option of wslpath either.
		if err != nil || !utf8.Valid(b) || !windowsPath(path) && !strings.HasPrefix(path, `\\`) {
			return nil, errAnswer
		}
		if h.wsl {
			if path, err = h.linuxPath(ctx, path); err != nil {
				return nil, err
			}
		}
		files = append(files, path)
	}
	return files, nil
}

func (h host) readMac(ctx context.Context) (Content, error) {
	out, exit, err := h.run(ctx, "osascript", "-l", "JavaScript", "-e", macFilesScript)
	if err != nil {
		return Content{}, withoutTool("osascript", err)
	}
	if exit != 0 {
		return Content{}, exited("osascript", exit)
	}
	text := strings.TrimSpace(string(out)) == `"text"`
	if !text {
		var files []string
		if err := json.Unmarshal(out, &files); err != nil || files == nil {
			return Content{}, errAnswer
		}
		if slices.ContainsFunc(files, func(f string) bool { return !strings.HasPrefix(f, "/") }) {
			return Content{}, errAnswer
		}
		if len(files) > 0 {
			return Content{Files: files}, nil
		}
	}

	out, exit, err = h.run(ctx, "osascript", "-e", "the clipboard as «class PNGf»")
	if err != nil {
		return Content{}, withoutTool("osascript", err)
	}
	if exit != 0 {
		return Content{}, nothing(text)
	}
	// osascript prints the data as «data PNGf<hex>».
	s := strings.TrimSpace(string(out))
	s, ok := strings.CutPrefix(s, "«data PNGf")
	s, ok2 := strings.CutSuffix(s, "»")
	if !ok || !ok2 {
		return Content{}, nothing(text)
	}
	img, err := hex.DecodeString(s)
	if err != nil {
		return Content{}, fmt.Errorf("tasker: reading the clipboard: %w", err)
	}
	if len(img) == 0 {
		return Content{}, nothing(text)
	}
	return Content{Image: img}, nil
}

// withoutTool is err, from running the tool that reads the clipboard, or a
// NoClipboardError when that tool is not there.
func withoutTool(tool string, err error) error {
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return &NoClipboardError{Hint: tool + " was not found; attach a file instead"}
	}
	return err
}

// fileLists are the types that hold copied files, GNOME's own last. Both are
// lines of addresses.
var fileLists = []string{"text/uri-list", "x-special/gnome-copied-files"}

func (h host) readLinux(ctx context.Context) (Content, error) {
	var tool string
	var list []string
	var paste func(kind string) []string
	switch {
	case h.getenv("WAYLAND_DISPLAY") != "":
		tool = "wl-paste"
		list = []string{tool, "--list-types"}
		paste = func(kind string) []string { return []string{tool, "--no-newline", "--type", kind} }
	case h.getenv("DISPLAY") != "":
		tool = "xclip"
		paste = func(kind string) []string { return []string{tool, "-selection", "clipboard", "-t", kind, "-o"} }
		list = paste("TARGETS")
	default:
		return Content{}, &NoClipboardError{Hint: "there is no display; attach a file instead"}
	}
	if _, err := h.lookPath(tool); err != nil {
		pkg := map[string]string{"wl-paste": "wl-clipboard", "xclip": "xclip"}[tool]
		return Content{}, &NoClipboardError{Hint: fmt.Sprintf("install %s, or attach a file instead", pkg)}
	}

	// Asking for a type the clipboard lacks may hang or fail unclearly, so the
	// types are checked first.
	out, exit, err := h.run(ctx, list...)
	if err != nil {
		return Content{}, err
	}
	if exit != 0 {
		return Content{}, ErrNothing
	}
	types := strings.Fields(string(out))
	for _, kind := range fileLists {
		if !slices.Contains(types, kind) {
			continue
		}
		out, exit, err := h.run(ctx, paste(kind)...)
		if err != nil {
			return Content{}, err
		}
		if exit != 0 {
			return Content{}, exited(tool, exit)
		}
		if files, err := h.listedFiles(string(out)); err != nil || len(files) > 0 {
			return Content{Files: files}, err
		}
	}
	if slices.Contains(types, "image/png") {
		img, exit, err := h.run(ctx, paste("image/png")...)
		if err != nil {
			return Content{}, err
		}
		if exit == 0 && len(img) > 0 {
			return Content{Image: img}, nil
		}
	}
	return Content{}, nothing(slices.ContainsFunc(types, isText))
}

// listedFiles is the files of a list of addresses. Web addresses, comments and
// GNOME's "copy" or "cut" are left out; a file that is elsewhere is an error.
func (h host) listedFiles(list string) ([]string, error) {
	var files []string
	for _, line := range strings.Split(list, "\n") {
		line = strings.TrimSpace(line)
		scheme, _, _ := strings.Cut(strings.ToLower(line), ":")
		if line == "" || line[0] == '#' || line == "copy" || line == "cut" || scheme == "http" || scheme == "https" {
			continue
		}
		path, ok, err := h.addressPath(line)
		if err != nil {
			return nil, errAnswer
		}
		if !ok {
			return nil, elsewhere(line)
		}
		files = append(files, path)
	}
	return files, nil
}

// elsewhere is the error for the address of a file that is not on this
// machine. It tells the file's name alone: the rest may hold a password.
func elsewhere(address string) error {
	_, rest, ok := strings.Cut(address, "://")
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		rest = rest[:i]
	}
	_, path, ok2 := strings.Cut(strings.TrimRight(rest, "/"), "/")
	name, err := url.PathUnescape(path[strings.LastIndex(path, "/")+1:])
	name = render.StripControl(name)
	if !ok || !ok2 || err != nil || name == "" {
		return errAnswer
	}
	return fmt.Errorf("tasker: %s is not on this machine", name)
}

// isText reports whether a type on a Linux clipboard is one of text; the names
// without a slash are X11's.
func isText(kind string) bool {
	return strings.HasPrefix(kind, "text/") || kind == "UTF8_STRING" || kind == "STRING" || kind == "TEXT"
}

// runCommand runs argv without a shell. A program that ran and failed gives its
// exit code and no error; one that could not run gives the error, and one that
// was stopped because ctx ended gives that of ctx.
func runCommand(ctx context.Context, argv ...string) ([]byte, int, error) {
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout = &out
	// A child the tool leaves must not hold us on its pipe past the limit.
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if err != nil && ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // the tool ended well; a child it left kept the pipe open
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out.Bytes(), ee.ExitCode(), nil
	}
	return out.Bytes(), 0, err
}
