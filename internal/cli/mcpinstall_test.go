package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// installScreen is what tasker mcp install prints, uncoloured.
const installScreen = `Register tasker's MCP server with Claude Code by running one of these:

Every project (recommended)
  Only you; the server works on whichever repository the session is in.
    claude mcp add --scope user tasker -- tasker mcp

This project, only you
    claude mcp add tasker -- tasker mcp

This project, everyone
  Claude writes .mcp.json; commit it.
    claude mcp add --scope project tasker -- tasker mcp
  or add this to the project's .mcp.json:
    {
      "mcpServers": {
        "tasker": {
          "command": "tasker",
          "args": ["mcp"]
        }
      }
    }

Outside a git repository the server starts but refuses each call.
`

// stubTasker points the PATH look-up and the running executable at the files
// given, for the rest of the test.
func stubTasker(t *testing.T, onPath string, pathErr error, self string) {
	t.Helper()
	oldLook, oldSelf := lookTasker, selfExecutable
	t.Cleanup(func() { lookTasker, selfExecutable = oldLook, oldSelf })
	lookTasker = func() (string, error) { return onPath, pathErr }
	selfExecutable = func() (string, error) { return self, nil }
}

// tempFile creates an empty file named name in a fresh temp directory.
func tempFile(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func runInstall(t *testing.T, dir string, args ...string) (string, string, int) {
	t.Helper()
	e, out := testEnv(dir, nil)
	code := runEnv(e, append([]string{"mcp", "install"}, args...), nil)
	return out.String(), e.stderr.(*bytes.Buffer).String(), code
}

func TestMcpInstallScreen(t *testing.T) {
	self := tempFile(t, "tasker")
	stubTasker(t, self, nil, self)
	dir := t.TempDir()
	if out, errOut, code := runInstall(t, dir); code != 0 || out != installScreen || errOut != "" {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	for _, args := range [][]string{{"--user"}, {"--project"}, {"extra"}} {
		if out, errOut, code := runInstall(t, dir, args...); code != 1 || out != "" || !strings.HasPrefix(errOut, "tasker:") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

// With colour on, commands are cyan, headings bold and the warning's prefix
// yellow; with the escapes taken out it is the plain screen.
func TestMcpInstallColor(t *testing.T) {
	self := tempFile(t, "tasker")
	stubTasker(t, "", exec.ErrNotFound, self)
	out, errOut, code := runInstall(t, t.TempDir(), "--color", "always")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{
		"    \x1b[36mclaude mcp add --scope user tasker -- tasker mcp\x1b[0m\n",
		"    \x1b[36mclaude mcp add tasker -- tasker mcp\x1b[0m\n",
		"    \x1b[36m{\x1b[0m\n",
		"\x1b[1mEvery project (recommended)\x1b[22m\n",
		"  \x1b[2mClaude writes .mcp.json; commit it.\x1b[22m\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if got := ansi.ReplaceAllString(out, ""); got != installScreen {
		t.Errorf("stdout without escapes:\n%s", got)
	}
	for _, want := range []string{
		"\x1b[93mtasker: warning:\x1b[0m tasker is not on PATH; install it with:\n",
		"    \x1b[36mgo install github.com/greendwin/tasker/cmd/tasker@latest\x1b[0m\n",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
}

// The warning goes to stderr, so whether it is painted is stderr's question:
// a terminal stdout leaves a redirected stderr plain, and the other way round.
func TestMcpInstallColorPerStream(t *testing.T) {
	clearNoColor(t)
	self := tempFile(t, "tasker")
	stubTasker(t, "", exec.ErrNotFound, self)

	run := func(terminal func(out, errOut *bytes.Buffer) *bytes.Buffer) (string, string) {
		e, out := testEnv(t.TempDir(), nil)
		e.colorMode = ""
		errOut := e.stderr.(*bytes.Buffer)
		e.terminal = terminals(terminal(out, errOut))
		if code := runEnv(e, []string{"mcp", "install"}, nil); code != 0 {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		return out.String(), errOut.String()
	}

	out, errOut := run(func(_, errOut *bytes.Buffer) *bytes.Buffer { return errOut })
	if strings.Contains(out, "\x1b") {
		t.Errorf("stdout is painted though it is not a terminal:\n%q", out)
	}
	if want := "\x1b[93mtasker: warning:"; !strings.Contains(errOut, want) {
		t.Errorf("stderr lacks %q:\n%q", want, errOut)
	}

	out, errOut = run(func(out, _ *bytes.Buffer) *bytes.Buffer { return out })
	if !strings.Contains(out, "\x1b[") {
		t.Errorf("stdout is not painted though it is a terminal:\n%q", out)
	}
	if strings.Contains(errOut, "\x1b") {
		t.Errorf("stderr is painted though it is not a terminal:\n%q", errOut)
	}
}

func TestMcpInstallPathCheck(t *testing.T) {
	self := tempFile(t, "tasker")
	other := tempFile(t, "tasker")
	link := filepath.Join(t.TempDir(), "tasker")
	symlinkOK := os.Symlink(self, link) == nil

	check := func(name, onPath string, pathErr error, wantWarn string) {
		t.Helper()
		stubTasker(t, onPath, pathErr, self)
		out, errOut, code := runInstall(t, t.TempDir())
		if code != 0 || out != installScreen || errOut != wantWarn {
			t.Errorf("%s: exit %d, stderr %q, want %q; stdout:\n%s", name, code, errOut, wantWarn, out)
		}
	}

	check("same", self, nil, "")
	if symlinkOK {
		check("symlink", link, nil, "")
	}
	check("other", other, nil, "tasker: warning: tasker on PATH is "+other+", not this binary ("+self+
		"); the client will start the one on PATH\n")
	check("missing", "", exec.ErrNotFound, "tasker: warning: tasker is not on PATH; install it with:\n"+
		"    go install github.com/greendwin/tasker/cmd/tasker@latest\n")
	hard := filepath.Join(t.TempDir(), "tasker")
	if os.Link(self, hard) == nil {
		check("hard link", hard, nil, "")
	}

	stubTasker(t, other, nil, self)
	selfExecutable = func() (string, error) { return "", errors.New("boom") }
	out, errOut, code := runInstall(t, t.TempDir())
	if want := "tasker: warning: cannot tell whether tasker on PATH (" + other + ") is this binary: boom\n"; code != 0 || out != installScreen || errOut != want {
		t.Errorf("unknown self: exit %d, stderr %q, want %q", code, errOut, want)
	}
}

// install never opens the board, so it works outside any repository.
func TestMcpInstallOutsideRepo(t *testing.T) {
	self := tempFile(t, "tasker")
	stubTasker(t, self, nil, self)
	out, errOut, code := runInstall(t, t.TempDir())
	if code != 0 || out != installScreen || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// The look-up searches PATH alone: a tasker in the current folder is not the
// one a client starts, and on Windows exec.LookPath would return it with
// exec.ErrDot instead.
func TestLookTaskerSearchesPathOnly(t *testing.T) {
	name := "tasker"
	if runtime.GOOS == "windows" {
		name = "tasker.exe"
	}
	onPath := t.TempDir()
	want := filepath.Join(onPath, name)
	if err := os.WriteFile(want, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, name), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	t.Setenv("PATH", strings.Join([]string{".", onPath}, string(os.PathListSeparator)))

	got, err := lookTasker()
	if err != nil || !sameFile(got, want) {
		t.Errorf("lookTasker = %q, %v; want %q", got, err, want)
	}

	t.Setenv("PATH", ".")
	if got, err := lookTasker(); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("only . on PATH: lookTasker = %q, %v; want exec.ErrNotFound", got, err)
	}
}

func TestMcpInstallHelpWarnsAboutUserScope(t *testing.T) {
	t.Parallel()

	out, _, code := runInstall(t, t.TempDir(), "--help")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	const line = "A server registered for every project (user scope) refuses calls made outside a\ngit repository."
	if !strings.Contains(out, line) {
		t.Errorf("--help lacks the user-scope line:\n%s", out)
	}
}
