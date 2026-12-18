package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const mcpJSON = `{
  "mcpServers": {
    "tasker": {
      "command": "tasker",
      "args": ["mcp"]
    }
  }
}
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

func TestMcpInstallScopes(t *testing.T) {
	self := tempFile(t, "tasker")
	stubTasker(t, self, nil, self)
	dir := t.TempDir()
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"local", nil, "claude mcp add tasker -- tasker mcp\n"},
		{"user", []string{"--user"}, "claude mcp add --scope user tasker -- tasker mcp\n"},
	} {
		out, errOut, code := runInstall(t, dir, c.args...)
		if code != 0 || out != c.want || errOut != "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", c.name, code, out, errOut)
		}
	}

	out, errOut, code := runInstall(t, dir, "--project")
	if code != 0 || errOut != "" ||
		!strings.HasPrefix(out, "claude mcp add --scope project tasker -- tasker mcp\n") ||
		!strings.HasSuffix(out, mcpJSON) || !strings.Contains(out, ".mcp.json") {
		t.Errorf("project: exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}

	if out, errOut, code := runInstall(t, dir, "--user", "--project"); code != 1 || out != "" ||
		errOut != "tasker: give only one of --user and --project\n" {
		t.Errorf("both: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if out, errOut, code := runInstall(t, dir, "extra"); code != 1 || out != "" || !strings.HasPrefix(errOut, "tasker:") {
		t.Errorf("extra: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestMcpInstallPathCheck(t *testing.T) {
	const plain = "claude mcp add tasker -- tasker mcp\n"
	self := tempFile(t, "tasker")
	other := tempFile(t, "tasker")
	link := filepath.Join(t.TempDir(), "tasker")
	symlinkOK := os.Symlink(self, link) == nil

	check := func(name, onPath string, pathErr error, wantWarn ...string) {
		t.Helper()
		stubTasker(t, onPath, pathErr, self)
		out, errOut, code := runInstall(t, t.TempDir())
		if code != 0 || out != plain {
			t.Errorf("%s: exit %d, stdout %q", name, code, out)
		}
		if len(wantWarn) == 0 {
			if errOut != "" {
				t.Errorf("%s: stderr %q, want none", name, errOut)
			}
			return
		}
		if !strings.HasPrefix(errOut, "tasker: warning: ") || strings.Count(errOut, "\n") != 1 {
			t.Errorf("%s: stderr %q, want one warning line", name, errOut)
		}
		for _, w := range wantWarn {
			if !strings.Contains(errOut, w) {
				t.Errorf("%s: stderr %q lacks %q", name, errOut, w)
			}
		}
	}

	check("same", self, nil)
	if symlinkOK {
		check("symlink", link, nil)
	}
	check("other", other, nil, other, self, "the client will start")
	check("missing", "", exec.ErrNotFound, "go install github.com/greendwin/tasker/cmd/tasker@latest")
}

// install never opens the board, so it works outside any repository.
func TestMcpInstallOutsideRepo(t *testing.T) {
	self := tempFile(t, "tasker")
	stubTasker(t, self, nil, self)
	out, errOut, code := runInstall(t, t.TempDir())
	if code != 0 || out != "claude mcp add tasker -- tasker mcp\n" || errOut != "" {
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
