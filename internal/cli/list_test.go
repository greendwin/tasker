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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

	dir := testrepo.New(t)
	seedTasks(t, dir)

	if out := listFrom(t, dir); strings.HasPrefix(out, "\n") {
		t.Errorf("list opens with a blank line:\n%q", out)
	}
}

// Review Focus 1: a verb's headline and its context tree stay one blank line
// apart; only list lost its leading blank line.
func TestVerbKeepsABlankLineBetweenHeadlineAndTree(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	out := mustRun(t, dir, "new", "Design the board")
	head, rest, ok := strings.Cut(out, "\n")
	if !ok || !strings.HasPrefix(rest, "\n") || strings.HasPrefix(rest, "\n\n") {
		t.Errorf("want headline, one blank line, then the tree; got %q (headline %q)", out, head)
	}
}

// z5: list --rev shows the tasks awaiting review, in context.
func TestListRevShowsOnlyTasksInReview(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "Story one"), "created")
	r := refOf(t, mustRun(t, dir, "add", s, "Under review"), "added")
	mustRun(t, dir, "add", s, "Still pending")
	mustRun(t, dir, "new", "Story two")
	mustRun(t, dir, "review", r)

	out := mustRun(t, dir, "list", "--rev")
	for _, want := range []string{"Story one", "Under review"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"Still pending", "Story two"} {
		if strings.Contains(out, not) {
			t.Errorf("has %q:\n%s", not, out)
		}
	}
}

func TestListRevWithNothingInReview(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	mustRun(t, dir, "new", "Story one")
	if out := mustRun(t, dir, "list", "--rev"); out != "No tasks awaiting review.\n" {
		t.Errorf("stdout = %q", out)
	}
}

// x7: list <ref>... shows only those subtrees.
func TestListRefsShowsOnlyThoseSubtrees(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "Story one"), "created")
	mustRun(t, dir, "add", s, "Child one")
	s2 := refOf(t, mustRun(t, dir, "new", "Story two"), "created")
	mustRun(t, dir, "add", s2, "Child two")

	out := mustRun(t, dir, "list", s)
	for _, want := range []string{"Story one", "Child one"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"Story two", "Child two"} {
		if strings.Contains(out, not) {
			t.Errorf("has %q:\n%s", not, out)
		}
	}
}

func TestListRefsHonoursAll(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "Story one"), "created")
	c := refOf(t, mustRun(t, dir, "add", s, "Done child"), "added")
	mustRun(t, dir, "add", s, "Open child")
	mustRun(t, dir, "done", c)

	if out := mustRun(t, dir, "list", s); strings.Contains(out, "Done child") {
		t.Errorf("closed child shown without --all:\n%s", out)
	}
	if out := mustRun(t, dir, "list", s, "--all"); !strings.Contains(out, "Done child") {
		t.Errorf("closed child hidden with --all:\n%s", out)
	}
}

func TestListRefsAndRevTogetherFail(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "Story one"), "created")
	_, errOut, code := run(t, dir, "list", s, "--rev")
	if code != 1 || errOut != "tasker: give only one of <ref>..., --rev and --todo\n" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestListUnknownRefFails(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	mustRun(t, dir, "new", "Story one")
	_, want, _ := run(t, dir, "view", "zz9")
	_, errOut, code := run(t, dir, "list", "zz9")
	if code != 1 || errOut != want {
		t.Errorf("exit %d, stderr %q, want %q", code, errOut, want)
	}
}

// m7: under --rev a row counts the subtasks in review or leading to one, so
// a story whose only such subtask is drawn carries no count, however many
// open subtasks it has outside the review set.
func TestListRevCountsOnlyTheReviewSet(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "Story"), "created")
	mustRun(t, dir, "add", s, "Still open")
	r := refOf(t, mustRun(t, dir, "add", s, "Ready"), "added")
	mustRun(t, dir, "review", r)

	out := mustRun(t, dir, "list", "--rev")
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, s+":") && strings.Contains(l, "subtask") {
			t.Errorf("story carries a count under --rev: %q", l)
		}
	}
	if !strings.Contains(out, "Ready") {
		t.Errorf("review leaf missing:\n%s", out)
	}
}

func TestListHelpHasNoControlBytes(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	out, _, _ := run(t, dir, "list", "--help")
	for _, b := range []byte(out) {
		if b < 0x20 && b != '\n' && b != '\t' {
			t.Fatalf("help holds byte %#x:\n%s", b, out)
		}
	}
}

func TestListTodoWithOneRefHints(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "Story one"), "created")
	_, errOut, code := run(t, dir, "list", "--todo", s)
	if code != 1 || !strings.Contains(errOut, "did you mean --todo="+s+"?") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	_, errOut, _ = run(t, dir, "list", "--todo=ui", s)
	if strings.Contains(errOut, "did you mean") {
		t.Errorf("hint given for --todo=ui: %q", errOut)
	}
}
