package gitbug

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/testrepo"
)

// Sync may run from a git hook, where GIT_DIR points elsewhere: git must
// still work on the repository tasker opened.
func TestGitNetClearsLocationVariables(t *testing.T) {
	dir := testrepo.New(t)
	gitDir := filepath.Join(dir, ".git")
	runGit(t, dir, "commit", "--allow-empty", "-m", "probe")
	head := runGit(t, dir, "rev-parse", "HEAD")
	t.Setenv("GIT_DIR", t.TempDir())
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	// --git-dir overrides GIT_DIR, so also probe a variable it does not
	// override: an empty object directory cannot find the commit.
	t.Setenv("GIT_OBJECT_DIRECTORY", t.TempDir())

	if kind, err := gitNet(context.Background(), gitDir, netIO{}, "cat-file", "-t", head); err != nil || trimNL(kind) != "commit" {
		t.Errorf("cat-file -t = %q, %v; want commit", kind, err)
	}
	out, err := gitNet(context.Background(), gitDir, netIO{}, "rev-parse", "--git-dir")
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Clean(trimNL(out)); got != gitDir {
		t.Errorf("git-dir = %q, want %q", got, gitDir)
	}
}

func trimNL(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

func TestGitNetTimesOut(t *testing.T) {
	dir := testrepo.New(t)
	gitDir := filepath.Join(dir, ".git")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			// Held open on purpose until the listener closes: the server never answers.
			defer func() { _ = c.Close() }()
		}
	}()
	prev := netTimeout
	netTimeout = 50 * time.Millisecond
	t.Cleanup(func() { netTimeout = prev })

	start := time.Now()
	_, err = gitNet(context.Background(), gitDir, netIO{}, "fetch", "git://"+ln.Addr().String()+"/x")
	if err == nil {
		t.Fatal("gitNet succeeded against a silent server")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("gitNet took %v, want under 5s", d)
	}
	if msg := err.Error(); !strings.Contains(msg, "timed out after 50ms") || strings.Contains(msg, "signal") {
		t.Errorf("err = %q, want a timeout reason", msg)
	}
}

func TestGitExitCodes(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitDir := filepath.Join(dir, ".git")
	runGit(t, dir, "commit", "--allow-empty", "-m", "a")
	a := runGit(t, dir, "rev-parse", "HEAD")
	runGit(t, dir, "commit", "--allow-empty", "-m", "b")
	b := runGit(t, dir, "rev-parse", "HEAD")

	for _, c := range []struct {
		x, y string
		want int
	}{{a, b, 0}, {b, a, 1}} {
		code, _, _, err := gitExit(gitDir, "merge-base", "--is-ancestor", c.x, c.y)
		if err != nil || code != c.want {
			t.Errorf("is-ancestor %.7s %.7s = %d, %v; want %d", c.x, c.y, code, err, c.want)
		}
	}
	code, _, stderr, err := gitExit(gitDir, "merge-base", "--is-ancestor", a, "0123456789012345678901234567890123456789")
	if err != nil || code != 128 || stderr == "" {
		t.Errorf("unknown commit = %d, %q, %v; want 128 with stderr", code, stderr, err)
	}
}

func TestGitEnvDropsLowercaseLocationVars(t *testing.T) {
	t.Setenv("git_dir", t.TempDir())
	for _, kv := range gitEnv() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.ToUpper(name) == "GIT_DIR" {
			t.Errorf("gitEnv keeps %q", kv)
		}
	}
}

func TestIsAncestorUnknownCommitErrs(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	runGit(t, dir, "commit", "--allow-empty", "-m", "a")
	a := runGit(t, dir, "rev-parse", "HEAD")
	_, err := isAncestor(filepath.Join(dir, ".git"), repository.Hash(a), repository.Hash("0123456789012345678901234567890123456789"))
	if err == nil || !strings.Contains(err.Error(), "exited 128") || !strings.Contains(err.Error(), "fatal:") {
		t.Errorf("err = %v, want exited 128 and git's fatal:", err)
	}
}

// A local git failure reads like a network one: the command, a colon, then
// the reason and git's own message.
func TestGitFailedText(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		code         int
		stderr, want string
	}{
		{128, "fatal: bad object\n", "tasker: git merge-base: exited 128: fatal: bad object"},
		{1, "", "tasker: git merge-base: exited 1"},
	} {
		if got := gitFailed("merge-base", c.code, c.stderr).Error(); got != c.want {
			t.Errorf("gitFailed = %q, want %q", got, c.want)
		}
	}
}

// Not finding git reads as tasker's own error, without Go's "exec:" prefix.
// Serial: it empties PATH.
func TestGitNetStartFailure(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := gitNet(context.Background(), t.TempDir(), netIO{}, "fetch")
	if err == nil {
		t.Fatal("gitNet without git on PATH succeeded")
	}
	got := netFailed("origin", err).Error()
	if !strings.HasPrefix(got, "tasker: cannot run git: ") || strings.Contains(got, "exec:") || strings.Count(got, "tasker:") != 1 {
		t.Errorf("error = %q, want one \"tasker: cannot run git: ...\" without exec:", got)
	}
}

// Wrapping an error twice must not double the prefix.
func TestNetFailedDoesNotDouble(t *testing.T) {
	t.Parallel()
	base := &netError{cmd: "git fetch", reason: "exited 128", err: errors.New("x")}
	once := netFailed("origin", base)
	twice := netFailed("origin", once)
	if once.Error() != "tasker: git fetch origin: exited 128" || twice.Error() != once.Error() {
		t.Errorf("once = %q, twice = %q", once, twice)
	}
	start := netFailed("origin", &startError{errors.New("boom")})
	if start.Error() != "tasker: cannot run git: boom" {
		t.Errorf("start = %q", start)
	}
}
