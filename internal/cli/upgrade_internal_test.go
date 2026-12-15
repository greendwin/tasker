package cli

import (
	"bytes"
	"io"
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

// These tests are in-package because whether stdin is a terminal is a seam:
// under go test stdin may or may not be one, so each test says which.

// stdinAsTerminal makes stdinIsTerminal answer terminal for the duration of
// one test.
func stdinAsTerminal(t *testing.T, terminal bool) {
	t.Helper()
	prev := stdinIsTerminal
	t.Cleanup(func() { stdinIsTerminal = prev })
	stdinIsTerminal = func(io.Reader) bool { return terminal }
}

// runWithStdin runs tasker with args and in as its stdin, returning its stdout,
// stderr and exit status.
func runWithStdin(dir, in string, args ...string) (string, string, int) {
	var out, errOut bytes.Buffer
	code := runWith(args, strings.NewReader(in), &out, &errOut, dir)
	return out.String(), errOut.String(), code
}

// bugRefs lists the git-bug refs of dir, one full name per line.
func bugRefs(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "for-each-ref", "--format=%(refname)", "refs/bugs/", "refs/identities/", "refs/remotes/")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git for-each-ref: %v", err)
	}
	return strings.TrimSpace(string(out))
}

const upgradePrompt = "Copy 1 git-bug ticket onto the board and keep refs/bugs, or move them (delete refs/bugs afterwards)? [c/m/q] "

func TestUpgradeAsksOnATerminal(t *testing.T) {
	stdinAsTerminal(t, true)

	t.Run("move", func(t *testing.T) {
		dir := testrepo.New(t)
		gitbugtest.Ticket(t, dir, "A", "")
		out, errOut, code := runWithStdin(dir, " M \n", "upgrade")
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, errOut)
		}
		if !strings.HasPrefix(out, upgradePrompt+"Imported 1 ticket and 1 identity.\nDeleted refs/bugs and refs/identities; backup in ") {
			t.Errorf("out = %q", out)
		}
		if left := bugRefs(t, dir); left != "" {
			t.Errorf("git-bug refs left after a move:\n%s", left)
		}
	})

	t.Run("copy", func(t *testing.T) {
		dir := testrepo.New(t)
		gitbugtest.Ticket(t, dir, "A", "")
		before := bugRefs(t, dir)
		out, errOut, code := runWithStdin(dir, "c\n", "upgrade")
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, errOut)
		}
		if out != upgradePrompt+"Imported 1 ticket and 1 identity.\n" {
			t.Errorf("out = %q", out)
		}
		if after := bugRefs(t, dir); after != before {
			t.Errorf("git-bug refs after a copy:\n%s\nwant\n%s", after, before)
		}
	})

	for name, in := range map[string]string{"quit": "q\n", "other": "yes\n", "eof": ""} {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)
			gitbugtest.Ticket(t, dir, "A", "")
			before := bugRefs(t, dir)
			out, errOut, code := runWithStdin(dir, in, "upgrade")
			if code != 0 || out != upgradePrompt+"Nothing imported.\n" || errOut != "" {
				t.Errorf("exit %d, out %q, stderr %q", code, out, errOut)
			}
			if after := bugRefs(t, dir); after != before {
				t.Errorf("git-bug refs changed:\n%s\nwant\n%s", after, before)
			}
			if gitbugtest.Head(t, dir, "tasker", "data") != "" {
				t.Errorf("refs/tasker/data written with nothing imported")
			}
		})
	}
}

func TestUpgradeRefusesWithoutAFlagOffATerminal(t *testing.T) {
	stdinAsTerminal(t, false)
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	before := bugRefs(t, dir)

	out, errOut, code := runWithStdin(dir, "m\n", "upgrade")
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "tasker: upgrade cannot ask here; run it with --copy (keep refs/bugs) or --move (delete refs/bugs)\n"
	if out != "" || errOut != want {
		t.Errorf("out %q, stderr %q; want stderr %q", out, errOut, want)
	}
	if after := bugRefs(t, dir); after != before {
		t.Errorf("git-bug refs changed:\n%s\nwant\n%s", after, before)
	}
	if gitbugtest.Head(t, dir, "tasker", "data") != "" {
		t.Errorf("refs/tasker/data written by a refused upgrade")
	}
}
