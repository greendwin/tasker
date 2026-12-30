package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"os"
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
	}, &calls
}

func TestReadImageWindows(t *testing.T) {
	t.Parallel()
	want := []byte("\x89PNG-bytes")
	h, calls := fakeHost("windows", nil, []string{"powershell.exe"}, func([]string) ([]byte, int, error) {
		return []byte(base64.StdEncoding.EncodeToString(want) + "\r\n"), 0, nil
	})
	got, err := h.readImage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("got %q, want %q", got, want)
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
	if _, err := h.readImage(context.Background()); !errors.Is(err, ErrNoImage) {
		t.Fatalf("exit 3: got %v, want ErrNoImage", err)
	}
}

func TestReadImageWSLFallsBackToTheFullPath(t *testing.T) {
	t.Parallel()
	h, calls := fakeHost("linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, nil, func([]string) ([]byte, int, error) {
		return []byte(base64.StdEncoding.EncodeToString([]byte("x"))), 0, nil
	})
	h.wsl = true
	if _, err := h.readImage(context.Background()); err != nil {
		t.Fatal(err)
	}
	const full = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
	if got := (*calls)[0].argv[0]; got != full {
		t.Fatalf("ran %q, want %q", got, full)
	}
}

func TestReadImageMac(t *testing.T) {
	t.Parallel()
	h, calls := fakeHost("darwin", nil, nil, func([]string) ([]byte, int, error) {
		return []byte("«data PNGf89504E47»\n"), 0, nil
	})
	got, err := h.readImage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "\x89PNG" {
		t.Fatalf("got %q", got)
	}
	if (*calls)[0].argv[0] != "osascript" {
		t.Fatalf("ran %q", (*calls)[0].argv)
	}

	h, _ = fakeHost("darwin", nil, nil, func([]string) ([]byte, int, error) { return nil, 1, nil })
	if _, err := h.readImage(context.Background()); !errors.Is(err, ErrNoImage) {
		t.Fatalf("got %v, want ErrNoImage", err)
	}
}

func TestReadImageLinux(t *testing.T) {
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
			got, err := h.readImage(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != "PNGDATA" {
				t.Fatalf("got %q", got)
			}
			if len(*calls) != 2 || !slices.Equal((*calls)[0].argv, c.list) || !slices.Equal((*calls)[1].argv, c.paste) {
				t.Fatalf("calls %v, want %v then %v", *calls, c.list, c.paste)
			}

			h, calls = fakeHost("linux", c.env, []string{c.tool}, func([]string) ([]byte, int, error) {
				return []byte("text/plain\nUTF8_STRING\n"), 0, nil
			})
			if _, err := h.readImage(context.Background()); !errors.Is(err, ErrNoImage) {
				t.Fatalf("got %v, want ErrNoImage", err)
			}
			if len(*calls) != 1 {
				t.Fatalf("pasted although no image type was listed: %v", *calls)
			}
		})
	}
}

func TestReadImageNoWay(t *testing.T) {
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
			_, err := h.readImage(context.Background())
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

// The tool that reads the clipboard may be missing: the user is told to attach
// a file, not that a program was not found.
func TestReadImageWithoutTheTool(t *testing.T) {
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
		_, err := h.readImage(context.Background())
		var nc *NoClipboardError
		if !errors.As(err, &nc) || !strings.Contains(nc.Hint, "attach a file") {
			t.Errorf("%s: got %v, want a NoClipboardError that says to attach a file", c.goos, err)
		}
	}
}

func TestReadImageEmptyOutput(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ goos, out string }{
		{"windows", ""},
		{"windows", "\r\n"},
		{"darwin", ""},
		{"darwin", "«data PNGf»\n"},
	} {
		h, _ := fakeHost(c.goos, nil, []string{"powershell.exe"}, func([]string) ([]byte, int, error) {
			return []byte(c.out), 0, nil
		})
		if img, err := h.readImage(context.Background()); !errors.Is(err, ErrNoImage) {
			t.Errorf("%s, output %q: got %q, %v; want ErrNoImage", c.goos, c.out, img, err)
		}
	}
}

func TestReadImageWindowsFailure(t *testing.T) {
	t.Parallel()
	h, _ := fakeHost("windows", nil, []string{"powershell.exe"}, func([]string) ([]byte, int, error) {
		return nil, 1, nil
	})
	_, err := h.readImage(context.Background())
	if err == nil || errors.Is(err, ErrNoImage) || !strings.Contains(err.Error(), "exited with 1") {
		t.Errorf("exit 1: got %v, want an error with the exit code", err)
	}
}

func TestReadImageMacMalformed(t *testing.T) {
	t.Parallel()
	read := func(out string) error {
		h, _ := fakeHost("darwin", nil, nil, func([]string) ([]byte, int, error) { return []byte(out), 0, nil })
		_, err := h.readImage(context.Background())
		return err
	}
	for _, out := range []string{"some text", "«data TIFF4D4D»", "«data PNGf8950"} {
		if err := read(out); !errors.Is(err, ErrNoImage) {
			t.Errorf("%q: got %v, want ErrNoImage", out, err)
		}
	}
	for _, out := range []string{"«data PNGf895»", "«data PNGfXY»"} {
		if err := read(out); err == nil || errors.Is(err, ErrNoImage) {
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
