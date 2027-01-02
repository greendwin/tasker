package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

// `tasker` with nothing to do prints its help, and that help is where a reader
// who has not read the README learns what tasker is: where the tasks are kept,
// how deep they nest, how they are addressed, and that the t: labels are not
// theirs. Each of those is pinned by a test of its own elsewhere; this is the
// check that the help still says them.
func TestRootHelpExplainsWhatTaskerIs(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var out, errOut bytes.Buffer
	if code := cli.Run([]string{}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}

	help := out.String()
	for _, want := range []string{
		"refs/tasker/data",
		"story",
		"subtask",
		"alias",
		`"t:"`,
	} {
		if !strings.Contains(help, want) {
			t.Errorf("the help does not mention %q:\n%s", want, help)
		}
	}

	for _, gone := range []string{"refs/bugs", "tasker.storage"} {
		if strings.Contains(help, gone) {
			t.Errorf("the help still mentions %q:\n%s", gone, help)
		}
	}

	// And it is still a help listing: every command a reader can run is on it.
	for _, name := range []string{"list", "view", "new", "add", "edit", "cat",
		"start", "review", "reset", "done", "cancel"} {
		if !strings.Contains(help, "\n  "+name+" ") {
			t.Errorf("the help does not list the %s command:\n%s", name, help)
		}
	}
}

// A test binary carries no version stamp from git tags (Go reports "(devel)"
// or nothing), so --version falls back to "dev" here. Real builds are covered
// by the mapping in TestDisplayVersion.
func TestVersionFlag(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var out, errOut bytes.Buffer
	if code := cli.Run([]string{"--version"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if got, want := out.String(), "tasker dev\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

// e8: -V is the short form of --version.
func TestVersionShortFlag(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var out, errOut bytes.Buffer
	if code := cli.Run([]string{"-V"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if got, want := out.String(), "tasker dev\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

// Before the board exists, a command that opened the repository names the
// git-bug tickets it does not show, last on stderr; once the board exists,
// git-bug's refs are git-bug's business and nothing is said.
func TestHintNamesUnimportedTicketsBeforeTheBoardExists(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "One", "")
	gitbugtest.Ticket(t, dir, "Two", "")

	_, errOut, code := run(t, dir, "list")
	if code != 0 {
		t.Fatalf("list: exit %d\n%s", code, errOut)
	}
	if want := "tasker: 2 git-bug tickets are not on the board; tasker upgrade imports them.\n"; !strings.HasSuffix(errOut, want) {
		t.Errorf("stderr = %q, want it to end %q", errOut, want)
	}

	mustRun(t, dir, "new", "x")
	if _, errOut, _ := run(t, dir, "list"); errOut != "" {
		t.Errorf("stderr once the board exists = %q, want nothing", errOut)
	}
}

// One git-bug ticket is named in the singular.
func TestHintNamesOneUnimportedTicket(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "One", "")

	_, errOut, code := run(t, dir, "list")
	if code != 0 {
		t.Fatalf("list: exit %d\n%s", code, errOut)
	}
	if want := "tasker: 1 git-bug ticket is not on the board; tasker upgrade imports it.\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
}

// Review Focus 5: this repository as it is today, a board with a task,
// tasker.storage=board still set and no refs/bugs, keeps working.
func TestThisRepositorysState(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	git(t, dir, "config", "tasker.storage", "board")
	mustRun(t, dir, "new", "A task")

	out, errOut, code := run(t, dir, "list")
	if code != 0 || errOut != "" {
		t.Errorf("list: exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "A task") {
		t.Errorf("list does not show the task:\n%s", out)
	}
	if out := mustRun(t, dir, "upgrade"); out != "No git-bug tickets to import.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n" {
		t.Errorf("upgrade = %q", out)
	}
}

// e4: /setup-tasker tells tasker from mcp-tasker (which also prints
// "tasker <version>") by `tasker tui --help`: tasker exits 0 anywhere,
// mcp-tasker has no tui command. Keep this passing outside a repository.
func TestTUIHelpExitsZeroOutsideARepository(t *testing.T) {
	t.Parallel()

	dir := t.TempDir() // not a git repository
	var out, errOut bytes.Buffer
	if code := cli.Run([]string{"tui", "--help"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "tui") {
		t.Errorf("no help text:\n%s", out.String())
	}
}
