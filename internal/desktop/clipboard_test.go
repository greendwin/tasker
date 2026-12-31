package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type call struct{ argv []string }

// fakeHost returns a host whose run records argv and answers from reply.
func fakeHost(goos string, env map[string]string, tools []string, reply func(argv []string) ([]byte, int, error)) (host, *[]call) {
	var calls []call
	return host{
		goos:   goos,
		getenv: func(k string) string { return env[k] },
		lookPath: func(name string) (string, error) {
			if slices.Contains(tools, name) {
				return "/bin/" + name, nil
			}
			return "", errors.New("not found")
		},
		run: func(_ context.Context, argv ...string) ([]byte, int, error) {
			calls = append(calls, call{argv})
			return reply(argv)
		},
		hostname: func() (string, error) { return "Desk", nil },
	}, &calls
}

// macReply answers the script that asks for files, and any other run with image
// and exit.
func macReply(files, image string, exit int) func([]string) ([]byte, int, error) {
	return func(argv []string) ([]byte, int, error) {
		if slices.Contains(argv, "JavaScript") {
			return []byte(files + "\n"), 0, nil
		}
		return []byte(image), exit, nil
	}
}

// linuxReply is a clipboard that offers types, by what each holds.
func linuxReply(types map[string]string) func([]string) ([]byte, int, error) {
	return func(argv []string) ([]byte, int, error) {
		if slices.Contains(argv, "--list-types") || slices.Contains(argv, "TARGETS") {
			return []byte(strings.Join(slices.Sorted(maps.Keys(types)), "\n") + "\n"), 0, nil
		}
		for kind, data := range types {
			if slices.Contains(argv, kind) {
				return []byte(data), 0, nil
			}
		}
		return nil, 1, nil
	}
}

func windowsFiles(paths ...string) string {
	out := "files\r\n"
	for _, p := range paths {
		out += base64.StdEncoding.EncodeToString([]byte(p)) + "\r\n"
	}
	return out
}

func TestReadClipboardFiles(t *testing.T) {
	t.Parallel()
	wayland, x11 := map[string]string{"WAYLAND_DISPLAY": "w"}, map[string]string{"DISPLAY": ":0"}
	tools := []string{"powershell.exe", "wl-paste", "xclip"}
	list := "# copied\r\nfile:///x/a%20b.log\r\nfile://localhost/x/%E7%94%BB%E9%9D%A2.txt\r\n" +
		"https://x.org/c.txt\r\n\r\nHTTP://x.org/d.txt\r\nfile://desk/x/e.txt\r\nfile:/x/f.txt\r\n"
	linux := []string{"/x/a b.log", "/x/画面.txt", "/x/e.txt", "/x/f.txt"}
	for _, c := range []struct {
		name, goos string
		env        map[string]string
		reply      func([]string) ([]byte, int, error)
		want       []string
	}{
		{"windows", "windows", nil, func([]string) ([]byte, int, error) {
			return []byte(windowsFiles(`C:\x\a b.log`, `D:\画面.txt`, `\\server\share\c.txt`)), 0, nil
		}, []string{`C:\x\a b.log`, `D:\画面.txt`, `\\server\share\c.txt`}},
		{"mac", "darwin", nil, macReply(`["/x/a b.log","/x/画面.txt"]`, "", 1), linux[:2]},
		{"wayland", "linux", wayland, linuxReply(map[string]string{"text/uri-list": list, "text/plain": "/x"}), linux},
		{"x11", "linux", x11, linuxReply(map[string]string{"text/uri-list": list, "text/plain": "/x"}), linux},
		{"gnome", "linux", wayland, linuxReply(map[string]string{
			"x-special/gnome-copied-files": "cut\nfile:///x/a%20b.log\nfile:///x/%E7%94%BB%E9%9D%A2.txt"}), linux[:2]},
	} {
		h, _ := fakeHost(c.goos, c.env, tools, c.reply)
		got, err := h.readClipboard(t.Context())
		if err != nil || !slices.Equal(got.Files, c.want) || got.Image != nil {
			t.Errorf("%s: got %q, %v; want the files %q", c.name, got, err, c.want)
		}
	}
}

// A copied file that is elsewhere is not left out in silence, nor is the image
// beside it, which may be its icon, taken for it.
func TestReadClipboardFilesElsewhere(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ list, name string }{
		{"file:///x/a.log\r\nfile://server/x/d%20e.txt\r\n", "d e.txt"},
		{"file://server/x/d.txt", "d.txt"},
		{"smb://server/share/%E7%94%BB%E9%9D%A2.txt", "画面.txt"},
		{"sftp://user:secret@server/x/folder/", "folder"},
		{"smb://server/x/a%1b%5B31m%0Ab.txt?secret#secret", "a[31mb.txt"},
	} {
		for _, types := range []map[string]string{
			{"text/uri-list": c.list, "text/plain": c.list},
			{"text/uri-list": c.list, "image/png": "PNGDATA"},
			{"x-special/gnome-copied-files": "copy\n" + c.list},
		} {
			h, _ := fakeHost("linux", map[string]string{"DISPLAY": ":0"}, []string{"xclip"}, linuxReply(types))
			got, err := h.readClipboard(t.Context())
			if want := "tasker: " + c.name + " is not on this machine"; err == nil || err.Error() != want || got.Files != nil || got.Image != nil {
				t.Errorf("%q: got %q, %v; want %q", types, got, err, want)
			}
		}
	}
	// What has no name of a file is not quoted.
	for _, list := range []string{"sftp://user:secret@server", "smb://server/", "mailto:secret@x.org", "secret", "smb://server/secret%zz"} {
		h, _ := fakeHost("linux", map[string]string{"DISPLAY": ":0"}, []string{"xclip"}, linuxReply(map[string]string{"text/uri-list": list}))
		got, err := h.readClipboard(t.Context())
		if err == nil || errors.Is(err, ErrText) || errors.Is(err, ErrNothing) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: got %q, %v; want an error that does not quote it", list, got, err)
		}
	}
}

func TestReadClipboardFilesWSL(t *testing.T) {
	t.Parallel()
	paths := map[string]string{
		`C:\x\a b.log`:                    "/mnt/c/x/a b.log",
		`\\wsl.localhost\Ubuntu\x\画面.txt`: "/x/画面.txt",
		`\\wsl$\Ubuntu\x\ends in space `:  "/x/ends in space ",
	}
	copied := slices.Sorted(maps.Keys(paths))
	h, calls := fakeHost("linux", nil, []string{"powershell.exe"}, func(argv []string) ([]byte, int, error) {
		if argv[0] == "powershell.exe" {
			return []byte(windowsFiles(copied...)), 0, nil
		}
		if len(argv) != 3 || argv[1] != "-u" || paths[argv[2]] == "" {
			return nil, 1, nil
		}
		return []byte(paths[argv[2]] + "\n"), 0, nil
	})
	h.wsl = true
	got, err := h.readClipboard(t.Context())
	if err != nil || len(got.Files) != len(copied) {
		t.Fatalf("got %q, %v", got, err)
	}
	for i, p := range copied {
		if got.Files[i] != paths[p] {
			t.Errorf("%q became %q, want %q", p, got.Files[i], paths[p])
		}
	}
	if len(*calls) != 1+len(copied) {
		t.Errorf("ran %q; want PowerShell once", *calls)
	}

	copied = []string{"\\\\wsl$\\Other\\a\x1b[31m.txt"}
	if _, err := h.readClipboard(t.Context()); err == nil || strings.Contains(err.Error(), "\x1b") {
		t.Errorf("got %q; want an error without control characters", err)
	}

	copied = []string{`C:\x\a b.log`, `\\server\share\c.txt`}
	got, err = h.readClipboard(t.Context())
	if err == nil || got.Files != nil || !strings.Contains(err.Error(), copied[1]) {
		t.Errorf("got %q, %v; want an error that names %s", got, err, copied[1])
	}
}

// An answer that is not as agreed is an error, and what it holds is not told.
func TestReadClipboardFilesMalformed(t *testing.T) {
	t.Parallel()
	encoded := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for _, c := range []struct{ goos, out string }{
		{"windows", "files\r\n"},
		{"windows", "files\r\nsecret!\r\n"},
		{"windows", windowsFiles(`C:\a.txt`) + "\r\n" + encoded(`C:\b.txt`) + "\r\n"},
		{"windows", windowsFiles("C:\\\xff.txt")},
		{"windows", windowsFiles("-secret")},
		{"windows", windowsFiles(`secret\a.txt`)},
		{"darwin", "secret"},
		{"darwin", ""},
		{"darwin", "null"},
		{"darwin", `{"secret":1}`},
		{"darwin", `["/x/a.txt"] secret`},
		{"darwin", `["secret"]`},
	} {
		h, _ := fakeHost(c.goos, nil, []string{"powershell.exe"}, func(argv []string) ([]byte, int, error) {
			return []byte(c.out), 0, nil
		})
		got, err := h.readClipboard(t.Context())
		if err == nil || errors.Is(err, ErrNothing) || errors.Is(err, ErrText) || got.Files != nil {
			t.Errorf("%s, %q: got %q, %v; want an error of its own", c.goos, c.out, got, err)
		} else if strings.Contains(err.Error(), "secret") {
			t.Errorf("%s, %q: the error tells what the clipboard holds: %v", c.goos, c.out, err)
		}
	}

	h, _ := fakeHost("linux", map[string]string{"DISPLAY": ":0"}, []string{"xclip"},
		linuxReply(map[string]string{"text/uri-list": "file:///x/a.txt\nfile:///secret%zz\n"}))
	if got, err := h.readClipboard(t.Context()); err == nil || got.Files != nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("a broken address: got %q, %v", got, err)
	}
}

// A list of files that is offered but not given is not passed over: the image
// beside it may be a file's icon.
func TestReadClipboardFilesFailure(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ goos, tool string }{{"linux", "wl-paste"}, {"darwin", "osascript"}} {
		h, _ := fakeHost(c.goos, map[string]string{"WAYLAND_DISPLAY": "w"}, []string{c.tool}, func(argv []string) ([]byte, int, error) {
			switch {
			case slices.Contains(argv, "--list-types"):
				return []byte("text/uri-list\nimage/png\n"), 0, nil
			case slices.Contains(argv, "text/uri-list"), slices.Contains(argv, "JavaScript"):
				return nil, 1, nil
			}
			return []byte("«data PNGf89504E47»"), 0, nil
		})
		got, err := h.readClipboard(t.Context())
		if err == nil || got.Image != nil || !strings.Contains(err.Error(), c.tool+" exited with 1") {
			t.Errorf("%s: got %q, %v; want an error with the exit code", c.goos, got, err)
		}
	}
}

func TestReadClipboardPrefersFiles(t *testing.T) {
	t.Parallel()
	h, _ := fakeHost("linux", map[string]string{"WAYLAND_DISPLAY": "w"}, []string{"wl-paste"},
		linuxReply(map[string]string{"text/uri-list": "file:///x/a.log\n", "image/png": "icon"}))
	if got, err := h.readClipboard(t.Context()); err != nil || !slices.Equal(got.Files, []string{"/x/a.log"}) || got.Image != nil {
		t.Errorf("linux: got %q, %v", got, err)
	}
	h, _ = fakeHost("darwin", nil, nil, macReply(`["/x/a.log"]`, "«data PNGf89504E47»", 0))
	if got, err := h.readClipboard(t.Context()); err != nil || !slices.Equal(got.Files, []string{"/x/a.log"}) || got.Image != nil {
		t.Errorf("mac: got %q, %v", got, err)
	}
	// On Windows the script decides. An image it cannot get does not end it.
	if strings.Contains(powershellScript, "{ exit 3 }") {
		t.Error("the script ends before it has asked for text")
	}
	files, image := strings.Index(powershellScript, "ContainsFileDropList()"), strings.Index(powershellScript, "ContainsImage()")
	if text := strings.Index(powershellScript, "ContainsText()"); files < 0 || image < files || text < image {
		t.Errorf("the script asks for files at %d, an image at %d, text at %d", files, image, text)
	}
}

func TestReadClipboardWebAddress(t *testing.T) {
	t.Parallel()
	types := map[string]string{"text/uri-list": "https://x.org/a.png\r\n", "image/png": "PNGDATA"}
	h, _ := fakeHost("linux", map[string]string{"DISPLAY": ":0"}, []string{"xclip"}, linuxReply(types))
	if got, err := h.readClipboard(t.Context()); err != nil || string(got.Image) != "PNGDATA" || got.Files != nil {
		t.Errorf("got %q, %v; want the image", got, err)
	}
	delete(types, "image/png")
	if got, err := h.readClipboard(t.Context()); !errors.Is(err, ErrText) {
		t.Errorf("without an image: got %q, %v; want ErrText", got, err)
	}
}

func TestReadClipboardText(t *testing.T) {
	t.Parallel()
	exits := func(exit int) func([]string) ([]byte, int, error) {
		return func([]string) ([]byte, int, error) { return nil, exit, nil }
	}
	for _, c := range []struct {
		name, goos string
		reply      func([]string) ([]byte, int, error)
		want       error
	}{
		{"windows, text", "windows", exits(4), ErrText},
		{"windows, nothing", "windows", exits(3), ErrNothing},
		{"mac, text", "darwin", macReply(`"text"`, "", 1), ErrText},
		{"mac, nothing", "darwin", macReply("[]", "", 1), ErrNothing},
		{"linux, text", "linux", linuxReply(map[string]string{"text/plain;charset=utf-8": "a"}), ErrText},
		{"linux, text of X11", "linux", linuxReply(map[string]string{"TARGETS": "", "UTF8_STRING": "a"}), ErrText},
		{"linux, nothing", "linux", exits(1), ErrNothing},
		{"linux, something else", "linux", linuxReply(map[string]string{"application/x-thing": "a"}), ErrNothing},
	} {
		h, _ := fakeHost(c.goos, map[string]string{"DISPLAY": ":0"}, []string{"powershell.exe", "xclip"}, c.reply)
		if got, err := h.readClipboard(t.Context()); !errors.Is(err, c.want) {
			t.Errorf("%s: got %q, %v; want %v", c.name, got, err, c.want)
		}
	}
}

func TestReadClipboardImageWindows(t *testing.T) {
	t.Parallel()
	want := []byte("\x89PNG-bytes")
	h, calls := fakeHost("windows", nil, []string{"powershell.exe"}, func([]string) ([]byte, int, error) {
		return []byte(base64.StdEncoding.EncodeToString(want) + "\r\n"), 0, nil
	})
	got, err := h.readClipboard(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Image) != string(want) || got.Files != nil {
		t.Fatalf("got %q, want the image %q", got, want)
	}
	argv := (*calls)[0].argv
	for _, flag := range []string{"-NoProfile", "-NonInteractive", "-STA"} {
		if !slices.Contains(argv, flag) {
			t.Errorf("argv %q lacks %s", argv, flag)
		}
	}

	h, _ = fakeHost("windows", nil, []string{"powershell.exe"}, func([]string) ([]byte, int, error) {
		return nil, 3, nil
	})
	if _, err := h.readClipboard(context.Background()); !errors.Is(err, ErrNothing) {
		t.Fatalf("exit 3: got %v, want ErrNothing", err)
	}
}

func TestReadClipboardWSLFallsBackToTheFullPath(t *testing.T) {
	t.Parallel()
	h, calls := fakeHost("linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, nil, func([]string) ([]byte, int, error) {
		return []byte(base64.StdEncoding.EncodeToString([]byte("x"))), 0, nil
	})
	h.wsl = true
	if _, err := h.readClipboard(context.Background()); err != nil {
		t.Fatal(err)
	}
	const full = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
	if got := (*calls)[0].argv[0]; got != full {
		t.Fatalf("ran %q, want %q", got, full)
	}
}

func TestReadClipboardImageMac(t *testing.T) {
	t.Parallel()
	h, calls := fakeHost("darwin", nil, nil, macReply("[]", "«data PNGf89504E47»\n", 0))
	got, err := h.readClipboard(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Image) != "\x89PNG" || got.Files != nil {
		t.Fatalf("got %q", got)
	}
	if (*calls)[0].argv[0] != "osascript" {
		t.Fatalf("ran %q", (*calls)[0].argv)
	}

	h, _ = fakeHost("darwin", nil, nil, macReply("[]", "", 1))
	if _, err := h.readClipboard(context.Background()); !errors.Is(err, ErrNothing) {
		t.Fatalf("got %v, want ErrNothing", err)
	}
}

func TestReadClipboardImageLinux(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		env   map[string]string
		tool  string
		list  []string
		paste []string
	}{
		{"wayland", map[string]string{"WAYLAND_DISPLAY": "w", "DISPLAY": ":0"}, "wl-paste",
			[]string{"wl-paste", "--list-types"},
			[]string{"wl-paste", "--no-newline", "--type", "image/png"}},
		{"x11", map[string]string{"DISPLAY": ":0"}, "xclip",
			[]string{"xclip", "-selection", "clipboard", "-t", "TARGETS", "-o"},
			[]string{"xclip", "-selection", "clipboard", "-t", "image/png", "-o"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			reply := func(argv []string) ([]byte, int, error) {
				if slices.Equal(argv, c.list) {
					return []byte("text/plain\nimage/png\n"), 0, nil
				}
				return []byte("PNGDATA"), 0, nil
			}
			h, calls := fakeHost("linux", c.env, []string{c.tool}, reply)
			got, err := h.readClipboard(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if string(got.Image) != "PNGDATA" || got.Files != nil {
				t.Fatalf("got %q", got)
			}
			if len(*calls) != 2 || !slices.Equal((*calls)[0].argv, c.list) || !slices.Equal((*calls)[1].argv, c.paste) {
				t.Fatalf("calls %v, want %v then %v", *calls, c.list, c.paste)
			}

			h, calls = fakeHost("linux", c.env, []string{c.tool}, func([]string) ([]byte, int, error) {
				return []byte("TIMESTAMP\nimage/bmp\n"), 0, nil
			})
			if _, err := h.readClipboard(context.Background()); !errors.Is(err, ErrNothing) {
				t.Fatalf("got %v, want ErrNothing", err)
			}
			if len(*calls) != 1 {
				t.Fatalf("pasted although no image type was listed: %v", *calls)
			}
		})
	}
}

func TestReadClipboardNoWay(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		env  map[string]string
		hint string
	}{
		{"wayland", map[string]string{"WAYLAND_DISPLAY": "w"}, "wl-clipboard"},
		{"x11", map[string]string{"DISPLAY": ":0"}, "xclip"},
		{"neither", nil, "attach a file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h, calls := fakeHost("linux", c.env, nil, func([]string) ([]byte, int, error) {
				t.Error("ran a command")
				return nil, 0, nil
			})
			_, err := h.readClipboard(context.Background())
			var nc *NoClipboardError
			if !errors.As(err, &nc) {
				t.Fatalf("got %v, want *NoClipboardError", err)
			}
			if !strings.Contains(nc.Hint, c.hint) {
				t.Fatalf("hint %q lacks %q", nc.Hint, c.hint)
			}
			if len(*calls) != 0 {
				t.Fatalf("calls: %v", *calls)
			}
		})
	}
}

// TestSleepHelper is no test: others run it as a program that takes a minute,
// or napTime.
func TestSleepHelper(t *testing.T) {
	t.Parallel()
	switch flag.Arg(0) {
	case "sleep":
		time.Sleep(time.Minute)
	case "nap":
		time.Sleep(napTime)
	}
}

const napTime = 3 * time.Second

// A program killed because the context ended has not told anything about the
// clipboard.
func TestRunCommandCancelled(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, exit, err := runCommand(ctx, self, "-test.run=^TestSleepHelper$", "sleep")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("runCommand = exit %d, %v; want the context's error", exit, err)
	}
}

// A killed tool may leave a child that holds the output pipe: the limit still
// holds.
func TestRunCommandCancelledWithAChildHoldingThePipe(t *testing.T) {
	t.Parallel()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err = runCommand(ctx, sh, "-c", "sleep 5 & sleep 5")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("runCommand error = %v; want the context's error", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("runCommand took %v for a limit of 200ms", took)
	}
}

// A tool that ends well and leaves a child in the background, as wl-copy does,
// still gives its output.
func TestRunCommandKeepsTheOutputOfAToolWithAChildLeft(t *testing.T) {
	t.Parallel()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	out, exit, err := runCommand(context.Background(), sh, "-c", "sleep 5 & echo hi")
	if err != nil || exit != 0 || string(out) != "hi\n" {
		t.Errorf("runCommand = %q, exit %d, %v; want hi, 0, nil", out, exit, err)
	}
}

// The tool that reads the clipboard may be missing: the user is told to attach
// a file, not that a program was not found.
func TestReadClipboardWithoutTheTool(t *testing.T) {
	t.Parallel()
	missing := "/no/such/folder/tool"
	for _, c := range []struct {
		goos string
		wsl  bool
		tool string // what run is asked for, which is not there
	}{
		{"linux", true, missing}, // by its full path
		{"windows", false, "tasker-no-such-tool"},
		{"darwin", false, "tasker-no-such-tool"},
	} {
		h, _ := fakeHost(c.goos, nil, nil, nil)
		h.wsl = c.wsl
		h.run = func(ctx context.Context, _ ...string) ([]byte, int, error) { return runCommand(ctx, c.tool) }
		_, err := h.readClipboard(context.Background())
		var nc *NoClipboardError
		if !errors.As(err, &nc) || !strings.Contains(nc.Hint, "attach a file") {
			t.Errorf("%s: got %v, want a NoClipboardError that says to attach a file", c.goos, err)
		}
	}
}

func TestReadClipboardEmptyOutput(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ goos, out string }{
		{"windows", ""},
		{"windows", "\r\n"},
		{"darwin", ""},
		{"darwin", "«data PNGf»\n"},
	} {
		h, _ := fakeHost(c.goos, nil, []string{"powershell.exe"}, macReply("[]", c.out, 0))
		if img, err := h.readClipboard(context.Background()); !errors.Is(err, ErrNothing) {
			t.Errorf("%s, output %q: got %q, %v; want ErrNothing", c.goos, c.out, img, err)
		}
	}
}

func TestReadClipboardWindowsFailure(t *testing.T) {
	t.Parallel()
	h, _ := fakeHost("windows", nil, []string{"powershell.exe"}, func([]string) ([]byte, int, error) {
		return nil, 1, nil
	})
	_, err := h.readClipboard(context.Background())
	if err == nil || errors.Is(err, ErrNothing) || !strings.Contains(err.Error(), "exited with 1") {
		t.Errorf("exit 1: got %v, want an error with the exit code", err)
	}
}

func TestReadClipboardMacMalformed(t *testing.T) {
	t.Parallel()
	read := func(out string) error {
		h, _ := fakeHost("darwin", nil, nil, macReply("[]", out, 0))
		_, err := h.readClipboard(context.Background())
		return err
	}
	for _, out := range []string{"some text", "«data TIFF4D4D»", "«data PNGf8950"} {
		if err := read(out); !errors.Is(err, ErrNothing) {
			t.Errorf("%q: got %v, want ErrNothing", out, err)
		}
	}
	for _, out := range []string{"«data PNGf895»", "«data PNGfXY»"} {
		if err := read(out); err == nil || errors.Is(err, ErrNothing) {
			t.Errorf("%q: got %v, want an error of its own", out, err)
		}
	}
}

func TestIsWSL(t *testing.T) {
	t.Parallel()
	for release, want := range map[string]bool{
		"6.18.58.1-microsoft-standard-WSL2\n": true,
		"4.4.0-19041-Microsoft\n":             true,
		"6.8.0-45-generic\n":                  false,
	} {
		file := filepath.Join(t.TempDir(), "osrelease")
		if err := os.WriteFile(file, []byte(release), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := isWSL(file); got != want {
			t.Errorf("isWSL of %q = %v, want %v", release, got, want)
		}
	}
	if isWSL(filepath.Join(t.TempDir(), "none")) {
		t.Error("isWSL without the file")
	}
}
