package cli_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// gitOut is the output of git in dir.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestCleanupReportWritesNothing(t *testing.T) {
	t.Parallel()

	dir, _ := withFiles(t, "a.png", "b.png")
	// An address that cannot be reached: the report must not try.
	gitOut(t, dir, "remote", "add", "origin", "ssh://nobody@127.0.0.1:1/nowhere.git")
	before := gitOut(t, dir, "for-each-ref")

	out, errOut, code := run(t, dir, "cleanup")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{"Board history", "Files ", "  png ", "Largest\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	if after := gitOut(t, dir, "for-each-ref"); after != before {
		t.Errorf("refs changed from\n%s\nto\n%s", before, after)
	}

	if _, _, code := run(t, dir, "cleanup", "abcd"); code == 0 {
		t.Error("cleanup takes no arguments yet")
	}
}

func TestCleanupReportEmptyRepository(t *testing.T) {
	t.Parallel()

	out, errOut, code := run(t, testrepo.New(t), "cleanup")
	if code != 0 || errOut != "" || !strings.HasPrefix(out, "Board history   0.0 MB   cannot be freed\n\nNo files on the board.") {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
}

func TestCleanupReportWithAnUnreadableTicket(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.png")
	mustRun(t, dir, "files", ref, "--remove", "1") // its data stays here, named by no ticket
	other := refOf(t, mustRun(t, dir, "new", "B"), "created")
	testrepo.Damage(t, dir, resolveTask(t, boardOf(t, dir), other).ID)

	out, errOut, code := run(t, dir, "cleanup")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, errOut)
	}
	if !strings.Contains(errOut, "cannot be read") {
		t.Errorf("stderr = %q, want the warning about the ticket", errOut)
	}
	if !strings.Contains(out, "On no task   1 file,") || !strings.Contains(out, "1 task this tasker cannot read might name them") {
		t.Errorf("no report:\n%s", out)
	}
}

func TestCleanupReportNamesAMachineOnlyWithARemote(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.png")
	mustRun(t, dir, "files", ref, "--remove", "1")
	// A section without a url, as a global remote.origin.tagopt makes, is no remote.
	gitOut(t, dir, "config", "remote.origin.tagopt", "--no-tags")
	out := mustRun(t, dir, "cleanup")
	if !strings.Contains(out, "tasker cleanup --unused\n") || strings.Contains(out, "(on this machine)") {
		t.Errorf("without a remote:\n%s", out)
	}
	gitOut(t, dir, "remote", "add", "up", "ssh://nobody@127.0.0.1:1/nowhere.git")
	if out := mustRun(t, dir, "cleanup"); !strings.Contains(out, "tasker cleanup --unused (on this machine)\n") {
		t.Errorf("with a remote:\n%s", out)
	}
}
