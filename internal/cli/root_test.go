package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/testrepo"
)

// `tasker` with nothing to do prints its help, and that help is where a reader
// who has not read the README learns what tasker is: where the tasks are kept,
// how deep they nest, how they are addressed, and that the t: labels are not
// theirs. Each of those is pinned by a test of its own elsewhere; this is the
// check that the help still says them.
func TestRootHelpExplainsWhatTaskerIs(t *testing.T) {
	dir := testrepo.New(t)

	var out, errOut bytes.Buffer
	if code := cli.Run(nil, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}

	help := out.String()
	for _, want := range []string{
		"refs/bugs",
		"refs/tasker/data",
		"tasker.storage=board",
		"story",
		"subtask",
		"alias",
		`"t:"`,
	} {
		if !strings.Contains(help, want) {
			t.Errorf("the help does not mention %q:\n%s", want, help)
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
	dir := testrepo.New(t)

	var out, errOut bytes.Buffer
	if code := cli.Run([]string{"-V"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if got, want := out.String(), "tasker dev\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}
