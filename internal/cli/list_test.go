package cli_test

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

// seeded are the titles seedTasks puts in a repository.
var seeded = []string{"Design the board", "Render the tree", "Wire the CLI"}

func TestListShowsCreatedTasks(t *testing.T) {
	dir := testrepo.New(t)
	seedTasks(t, dir)

	var out bytes.Buffer
	if code := cli.Run([]string{"list"}, &out, io.Discard, dir); code != 0 {
		t.Fatalf("exit %d\n%s", code, out.String())
	}

	// Each seeded title appears exactly once. Creation order is deliberately
	// not asserted: these tasks carry no t:ord: key, so siblings fall back to
	// the entity id, which is a content hash and says nothing about when a
	// task was made. Task 8's TestAddCreatesChildrenInOrder covers ordering
	// once `tasker add` writes t:ord: keys.
	for _, title := range seeded {
		if n := strings.Count(out.String(), title); n != 1 {
			t.Errorf("title %q appears %d times, want 1\n%s", title, n, out.String())
		}
	}
	// stdout is a buffer, not a terminal, so --color=auto must stay off.
	if strings.Contains(out.String(), "\x1b") {
		t.Errorf("output contains an escape sequence:\n%q", out.String())
	}
}

func TestListOnRepoWithNoTasks(t *testing.T) {
	dir := testrepo.New(t)

	var out bytes.Buffer
	code := cli.Run([]string{"list"}, &out, io.Discard, dir)

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := out.String(); got != "No tasks to show.\n" {
		t.Errorf("out = %q, want %q", got, "No tasks to show.\n")
	}
}

// Review Focus 5: the repository is discovered from wherever tasker is run,
// so the same board prints from a nested directory and from a linked worktree.
func TestListFromSubdirectoryAndWorktree(t *testing.T) {
	dir := testrepo.New(t)
	// A worktree cannot be added to a repository with an unborn HEAD, and the
	// commit is harmless to the task refs.
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "root")
	seedTasks(t, dir)

	want := listFrom(t, dir)

	t.Run("subdirectory", func(t *testing.T) {
		nested := filepath.Join(dir, "a", "b", "c")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if got := listFrom(t, nested); got != want {
			t.Errorf("from %s:\n%q\nwant\n%q", nested, got, want)
		}
	})

	t.Run("worktree", func(t *testing.T) {
		// No skip guard for a missing git: this test has already run git
		// twice by now, through the helper that fails the test when it
		// cannot, so a skip here could never be reached.
		wt := filepath.Join(t.TempDir(), "wt")
		git(t, dir, "worktree", "add", "--quiet", wt)

		if got := listFrom(t, wt); got != want {
			t.Errorf("from %s:\n%q\nwant\n%q", wt, got, want)
		}
	})
}

func TestListAllIncludesEveryTask(t *testing.T) {
	dir := testrepo.New(t)
	seedTasks(t, dir)

	plain := listFrom(t, dir)
	var out bytes.Buffer
	if code := cli.Run([]string{"list", "--all"}, &out, io.Discard, dir); code != 0 {
		t.Fatalf("exit %d", code)
	}

	// Every task here is pending, so --all is exactly what opens the "[ ]"
	// marker that plain list holds blank.
	if strings.Contains(plain, "[ ]") {
		t.Errorf("list showed a pending marker:\n%s", plain)
	}
	if n := strings.Count(out.String(), "[ ]"); n != len(seeded) {
		t.Errorf("list --all showed %d pending markers, want %d:\n%s", n, len(seeded), out.String())
	}
}

func TestListWithColorAlwaysEmitsEscapes(t *testing.T) {
	dir := testrepo.New(t)
	seedTasks(t, dir)

	var out bytes.Buffer
	if code := cli.Run([]string{"list", "--color=always"}, &out, io.Discard, dir); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out.String(), "\x1b") {
		t.Errorf("--color=always produced no escape sequence:\n%q", out.String())
	}
}

// A mistyped --color value is a user error: rendering something other than
// what was asked is the worse failure, so the run stops. This is pinned here
// rather than left to the root command because cobra runs only the nearest
// PersistentPreRunE in the chain — a subcommand that defines one of its own
// would silently take this validation out of the chain for that command.
func TestListWithInvalidColorValueFails(t *testing.T) {
	dir := testrepo.New(t)

	var out, errBuf bytes.Buffer
	code := cli.Run([]string{"list", "--color=bogus"}, &out, &errBuf, dir)

	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
	want := `tasker: invalid --color value "bogus": want "auto", "always" or "never"` + "\n"
	if got := errBuf.String(); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestListOutsideGitRepositoryFails(t *testing.T) {
	dir := t.TempDir()

	var out, errBuf bytes.Buffer
	code := cli.Run([]string{"list"}, &out, &errBuf, dir)

	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
	if msg := errBuf.String(); !strings.HasPrefix(msg, "tasker: ") || strings.Contains(msg, "tasker: tasker: ") {
		t.Errorf("stderr = %q, want a single \"tasker: \" prefix", msg)
	}
}

// listFrom runs `tasker list` with dir as the working directory and returns
// its stdout, failing the test on a non-zero exit.
func listFrom(t *testing.T, dir string) string {
	t.Helper()

	var out, errBuf bytes.Buffer
	if code := cli.Run([]string{"list"}, &out, &errBuf, dir); code != 0 {
		t.Fatalf("list in %s: exit %d\n%s", dir, code, errBuf.String())
	}
	return out.String()
}

func seedTasks(t *testing.T, dir string) {
	t.Helper()

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("gitbug.Open: %v", err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()

	for _, title := range seeded {
		if _, err := r.Create(title, "", nil); err != nil {
			t.Fatalf("Create(%q): %v", title, err)
		}
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
}

// k2: list opens with its first row, not a blank line.
func TestListStartsWithTheTree(t *testing.T) {
	dir := testrepo.New(t)
	seedTasks(t, dir)

	if out := listFrom(t, dir); strings.HasPrefix(out, "\n") {
		t.Errorf("list opens with a blank line:\n%q", out)
	}
}

// Review Focus 1: a verb's headline and its context tree stay one blank line
// apart; only list lost its leading blank line.
func TestVerbKeepsABlankLineBetweenHeadlineAndTree(t *testing.T) {
	dir := testrepo.New(t)

	out := mustRun(t, dir, "new", "Design the board")
	head, rest, ok := strings.Cut(out, "\n")
	if !ok || !strings.HasPrefix(rest, "\n") || strings.HasPrefix(rest, "\n\n") {
		t.Errorf("want headline, one blank line, then the tree; got %q (headline %q)", out, head)
	}
}
