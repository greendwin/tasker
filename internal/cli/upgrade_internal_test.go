package cli

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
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

func gitIn(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

const upgradePrompt = "Copy 1 git-bug ticket and 1 identity onto the board and keep refs/bugs, or move them (delete refs/bugs afterwards)? [c/m/q] "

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
		if left := GitBugRefs(t, dir); left != "" {
			t.Errorf("git-bug refs left after a move:\n%s", left)
		}
	})

	t.Run("copy", func(t *testing.T) {
		dir := testrepo.New(t)
		gitbugtest.Ticket(t, dir, "A", "")
		before := GitBugRefs(t, dir)
		out, errOut, code := runWithStdin(dir, "c\n", "upgrade")
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, errOut)
		}
		if out != upgradePrompt+"Imported 1 ticket and 1 identity.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n" {
			t.Errorf("out = %q", out)
		}
		if after := GitBugRefs(t, dir); after != before {
			t.Errorf("git-bug refs after a copy:\n%s\nwant\n%s", after, before)
		}
	})

	for name, in := range map[string]string{"quit": "q\n", "other": "yes\n", "eof": ""} {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)
			gitbugtest.Ticket(t, dir, "A", "")
			before := GitBugRefs(t, dir)
			out, errOut, code := runWithStdin(dir, in, "upgrade")
			if code != 0 || out != upgradePrompt+"Nothing imported.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n" || errOut != "" {
				t.Errorf("exit %d, out %q, stderr %q", code, out, errOut)
			}
			if after := GitBugRefs(t, dir); after != before {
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
	before := GitBugRefs(t, dir)

	out, errOut, code := runWithStdin(dir, "m\n", "upgrade")
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "tasker: upgrade cannot ask here; run it with --copy (keep refs/bugs) or --move (delete refs/bugs)\n"
	if out != "" || errOut != want {
		t.Errorf("out %q, stderr %q; want stderr %q", out, errOut, want)
	}
	if after := GitBugRefs(t, dir); after != before {
		t.Errorf("git-bug refs changed:\n%s\nwant\n%s", after, before)
	}
	if gitbugtest.Head(t, dir, "tasker", "data") != "" {
		t.Errorf("refs/tasker/data written by a refused upgrade")
	}
}

// Declining the prompt prints no hint to run the command already running.
func TestUpgradeDeclinedPrintsNoTicketHint(t *testing.T) {
	stdinAsTerminal(t, true)
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")

	_, errOut, _ := runWithStdin(dir, "q\n", "upgrade")
	if errOut != "" {
		t.Errorf("stderr = %q, want none", errOut)
	}
}

func TestUpgradePromptCountsIdentities(t *testing.T) {
	stdinAsTerminal(t, true)

	t.Run("identities only", func(t *testing.T) {
		dir := testrepo.New(t)
		id := gitbugtest.Ticket(t, dir, "A", "")
		gitIn(t, dir, "", "update-ref", "-d", "refs/bugs/"+id)
		out, _, _ := runWithStdin(dir, "q\n", "upgrade")
		want := "Copy 1 identity onto the board and keep refs/bugs, or move it (delete refs/bugs afterwards)? [c/m/q] Nothing imported.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n"
		if out != want {
			t.Errorf("out = %q, want %q", out, want)
		}
	})
	t.Run("tickets and identities", func(t *testing.T) {
		dir := testrepo.New(t)
		gitbugtest.Ticket(t, dir, "A", "")
		gitbugtest.Ticket(t, dir, "B", "")
		out, _, _ := runWithStdin(dir, "q\n", "upgrade")
		want := "Copy 2 git-bug tickets and 1 identity onto the board and keep refs/bugs, or move them (delete refs/bugs afterwards)? [c/m/q] Nothing imported.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n"
		if out != want {
			t.Errorf("out = %q, want %q", out, want)
		}
	})
}

// The staging ref went before the import failed on signed history; the
// report says so rather than leaving the user to find it out.
func TestUpgradeReportsStepsDoneBeforeAFailure(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitIn(t, dir, "", "commit", "--quiet", "--allow-empty", "-m", "root")
	id := gitbugtest.Ticket(t, dir, "Signed", "")
	head := gitIn(t, dir, "", "rev-parse", "refs/bugs/"+id)
	tree := gitIn(t, dir, "", "rev-parse", head+"^{tree}")
	raw := "tree " + tree + "\nparent " + head + "\n" +
		"author T <t@example.com> 1700000000 +0000\ncommitter T <t@example.com> 1700000000 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n \n eA==\n -----END PGP SIGNATURE-----\n\nsigned\n"
	signed := gitIn(t, dir, raw, "hash-object", "-t", "commit", "-w", "--stdin")
	gitIn(t, dir, "", "update-ref", "refs/bugs/"+id, signed, head)
	gitIn(t, dir, "", "update-ref", "refs/tasker/upgrade", "HEAD")

	out, errOut, code := runWithStdin(dir, "", "upgrade", "--copy")
	if code == 0 {
		t.Fatalf("exit 0, want a failure; stderr %q", errOut)
	}
	if want := "Removed refs/tasker/upgrade left by an earlier tasker upgrade.\n"; out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

func TestUpgradePromptForTicketsOnlyFetchedFromARemote(t *testing.T) {
	stdinAsTerminal(t, true)
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "Fetched", "")
	gitIn(t, dir, "", "update-ref", "refs/remotes/origin/bugs/"+id, "refs/bugs/"+id)
	gitIn(t, dir, "", "update-ref", "-d", "refs/bugs/"+id)
	for _, ref := range strings.Fields(gitIn(t, dir, "", "for-each-ref", "--format=%(refname)", "refs/identities/")) {
		gitIn(t, dir, "", "update-ref", "-d", ref)
	}

	out, _, _ := runWithStdin(dir, "q\n", "upgrade")
	want := "1 git-bug ticket only fetched from a remote: copy imports nothing; move merges it, imports it and deletes refs/bugs afterwards. Copy or move? [c/m/q] Nothing imported.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

// A board write that fails imported nothing, so the report claims no import.
func TestUpgradeReportsNoImportWhenTheBoardWriteFails(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	lock := filepath.Join(gitIn(t, dir, "", "rev-parse", "--absolute-git-dir"), "refs", "tasker", "data.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	out, errOut, code := runWithStdin(dir, "", "upgrade", "--copy")
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("out = %q, want nothing", out)
	}
	// The rest of the line is git's wording.
	if !strings.HasPrefix(errOut, "tasker: ") || !strings.Contains(errOut, "refs/tasker/data") || strings.Count(errOut, "\n") != 1 {
		t.Errorf("stderr = %q, want only the failed board write", errOut)
	}
	if gitbugtest.Head(t, dir, "tasker", "data") != "" {
		t.Errorf("refs/tasker/data written")
	}
}

// With an identity to copy, the question is the usual one, but a line before
// it names the tickets only a move imports.
func TestUpgradePromptNamesFetchedTicketsBesideIdentities(t *testing.T) {
	stdinAsTerminal(t, true)
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "Fetched", "")
	gitIn(t, dir, "", "update-ref", "refs/remotes/origin/bugs/"+id, "refs/bugs/"+id)
	gitIn(t, dir, "", "update-ref", "-d", "refs/bugs/"+id)

	out, _, _ := runWithStdin(dir, "q\n", "upgrade")
	want := "1 git-bug ticket only fetched from a remote: move merges and imports it; copy leaves it out.\n" +
		"Copy 1 identity onto the board and keep refs/bugs, or move it (delete refs/bugs afterwards)? [c/m/q] Nothing imported.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

// A move refused for changed tickets that still imported one, whose heal then
// fails: stderr is the refusal and its advice, then the heal error on a line
// of its own, each with the one prefix.
func TestUpgradeChangedImportThenFailedHealKeepsOnePrefixPerError(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	changed := gitbugtest.Ticket(t, dir, "Changed", "")
	if _, _, code := runWithStdin(dir, "", "upgrade", "--copy"); code != 0 {
		t.Fatalf("copy exit %d", code)
	}
	gitbugtest.Comment(t, dir, changed, "later")
	gitbugtest.Ticket(t, dir, "Fresh", "")

	var out, errOut bytes.Buffer
	opens := 0
	e := &env{dir: dir, stdout: &out, stderr: &errOut, colorMode: "never", onOpen: func(*app.App) {
		// The import is over by the time the heal opens the board, the one
		// time the command does; a held lock then fails the heal's write.
		if opens++; opens > 1 {
			t.Error("the board was opened again: the lock may now fail something else than the heal")
		}
		lock := filepath.Join(gitIn(t, dir, "", "rev-parse", "--absolute-git-dir"), "refs", "tasker", "data.lock")
		if err := os.WriteFile(lock, nil, 0o644); err != nil {
			t.Error(err)
		}
	}}
	if code := runEnv(e, []string{"upgrade", "--move"}, strings.NewReader("")); code != 1 {
		t.Fatalf("exit %d, want 1; stderr %q", code, errOut.String())
	}
	if !strings.HasPrefix(out.String(), "Imported 1 ticket and ") {
		t.Errorf("out = %q, want the one fresh ticket imported", out.String())
	}
	errText := errOut.String()
	if strings.Contains(errText, "tasker: tasker:") {
		t.Errorf("stderr doubles a prefix: %q", errText)
	}
	want := "tasker: these changed in git-bug since an earlier import, so nothing was deleted.\n" +
		"The import landed; refs/bugs was kept. Deleting these refs by hand drops git-bug's newer edits.\n" +
		"tasker: "
	if !strings.HasPrefix(errText, want) || strings.Count(errText, "\n") != 4 || !strings.Contains(errText, "refs/tasker/data") || !strings.HasSuffix(errText, "run tasker upgrade again once this is fixed, to save the new tasks' aliases.\n") {
		t.Errorf("stderr = %q, want %q, then the heal error on one line and the rerun advice", errText, want)
	}
}

func TestCopyOrMovePromptPluralForms(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		local, tracking, identities int
		want                        string
	}{
		{0, 2, 0, "2 git-bug tickets only fetched from a remote: copy imports nothing; move merges them, imports them"},
		{1, 2, 0, "2 git-bug tickets only fetched from a remote: move merges and imports them; copy leaves them out."},
	} {
		if got := copyOrMovePrompt(c.local, c.tracking, c.identities); !strings.HasPrefix(got, c.want) {
			t.Errorf("copyOrMovePrompt(%d, %d, %d) = %q, want it to start %q", c.local, c.tracking, c.identities, got, c.want)
		}
	}
}

// Identities that exist only under a remote-tracking ref are still offered.
func TestUpgradePromptForIdentitiesOnlyUnderATrackingRef(t *testing.T) {
	stdinAsTerminal(t, true)
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	ident := gitIn(t, dir, "", "for-each-ref", "--format=%(refname)", "refs/identities/")
	gitIn(t, dir, "", "update-ref", "refs/remotes/origin/identities/"+strings.TrimPrefix(ident, "refs/identities/"), ident)
	gitIn(t, dir, "", "update-ref", "-d", ident)
	gitIn(t, dir, "", "update-ref", "-d", "refs/bugs/"+id)

	out, _, _ := runWithStdin(dir, "q\n", "upgrade")
	for _, want := range []string{
		"Copy 1 identity onto the board and keep refs/bugs, or move it (delete refs/bugs afterwards)? [c/m/q] ",
		"Nothing imported.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("out = %q, want it to contain %q", out, want)
		}
	}
}

// Declining the git-bug import still runs the superpowers step.
func TestUpgradeSuperpowersRunsAfterADeclinedGitBugPrompt(t *testing.T) {
	stdinAsTerminal(t, true)
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	p := filepath.Join(dir, "docs", "superpowers", "specs", "s.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# S\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, errOut, code := runWithStdin(dir, "n\n", "upgrade")

	if code != 0 {
		t.Fatalf("exit %d\n%s", code, errOut)
	}
	if !strings.HasPrefix(out, upgradePrompt+"Nothing imported.\nNo .tasker/ to import.\nSuperpowers: created 1 story and 0 plan tasks.\n") {
		t.Errorf("out = %q", out)
	}
}
