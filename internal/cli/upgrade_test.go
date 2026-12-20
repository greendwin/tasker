package cli_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestUpgradeNothingToImport(t *testing.T) {
	dir := testrepo.New(t)
	if out := mustRun(t, dir, "upgrade", "--copy"); out != "No git-bug tickets to import.\nNo superpowers specs or plans.\n" {
		t.Errorf("out = %q", out)
	}
	// Nothing to import asks nothing, flag or not.
	if out := mustRun(t, dir, "upgrade"); out != "No git-bug tickets to import.\nNo superpowers specs or plans.\n" {
		t.Errorf("out without a flag = %q", out)
	}
}

// Review Focus 3: imported tickets are root rows, closed ones marked done.
// A plain git-bug ticket carries no t:alias: label; the heal that follows the
// import gives each open one, and a closed one is addressed by its short id.
func TestUpgradeCopyEndToEnd(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "Open ticket", "")
	closed := gitbugtest.Ticket(t, dir, "Closed ticket", "")
	gitbugtest.Close(t, dir, closed)
	before := cli.GitBugRefs(t, dir)

	if out := mustRun(t, dir, "upgrade", "--copy"); out != "Imported 2 tickets and 1 identity.\nNo superpowers specs or plans.\n" {
		t.Errorf("out = %q", out)
	}
	if after := cli.GitBugRefs(t, dir); after != before {
		t.Errorf("git-bug refs after a copy:\n%s\nwant\n%s", after, before)
	}

	list := mustRun(t, dir, "list", "--all", "--color", "never")
	for _, row := range []string{"a1: [ ] Open ticket", closed[:7] + ": [x] Closed ticket"} {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(row) + `$`).MatchString(list) {
			t.Errorf("list --all has no root row %q:\n%s", row, list)
		}
	}
	if view := mustRun(t, dir, "view", closed[:7], "--color", "never"); !strings.Contains(view, "Closed ticket") {
		t.Errorf("view %s:\n%s", closed[:7], view)
	}
}

func TestUpgradeMoveEndToEnd(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")

	out := mustRun(t, dir, "upgrade", "--move")
	backups, err := filepath.Glob(filepath.Join(dir, ".git", "tasker", "backup-*.bundle"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, %v; want one", backups, err)
	}
	want := "Imported 1 ticket and 1 identity.\n" +
		"Deleted refs/bugs and refs/identities; backup in " + backups[0] + ".\n" +
		"No superpowers specs or plans.\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	if left := cli.GitBugRefs(t, dir); left != "" {
		t.Errorf("git-bug refs left after a move:\n%s", left)
	}
}

func TestUpgradeRefusesBothFlags(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	before := cli.GitBugRefs(t, dir)
	out, errOut, code := run(t, dir, "upgrade", "--copy", "--move")
	if code != 1 || !strings.HasPrefix(errOut, "tasker: ") {
		t.Errorf("exit %d, stderr %q; want 1 and a tasker: error", code, errOut)
	}
	if out != "" || cli.GitBugRefs(t, dir) != before {
		t.Errorf("stdout %q; refs changed: %v", out, cli.GitBugRefs(t, dir) != before)
	}
}

// Review Focus 4: run from a linked worktree, the import lands on the board
// every worktree shares.
func TestUpgradeFromALinkedWorktree(t *testing.T) {
	dir := testrepo.New(t)
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "root")
	gitbugtest.Ticket(t, dir, "From the worktree", "")
	wt := filepath.Join(t.TempDir(), "wt")
	git(t, dir, "worktree", "add", "--quiet", wt)

	if out := mustRun(t, wt, "upgrade", "--copy"); out != "Imported 1 ticket and 1 identity.\nNo superpowers specs or plans.\n" {
		t.Errorf("out = %q", out)
	}
	if list := mustRun(t, dir, "list", "--color", "never"); !strings.Contains(list, "From the worktree") {
		t.Errorf("the main checkout's list lacks the ticket:\n%s", list)
	}
}

func TestUpgradeChangedTicketsRefuseTheMove(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	mustRun(t, dir, "upgrade", "--copy")
	gitbugtest.Comment(t, dir, id, "later")
	before := cli.GitBugRefs(t, dir)

	out, errOut, code := run(t, dir, "upgrade", "--move")
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	want := "Imported 0 tickets and 0 identities.\n" +
		"Kept as the board has them (changed in git-bug since an earlier import): bugs/" + id[:7] + "\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	wantErr := "tasker: these changed in git-bug since an earlier import, so nothing was deleted.\n" +
		"The import landed; refs/bugs was kept. Deleting these refs by hand drops git-bug's newer edits.\n"
	if errOut != wantErr {
		t.Errorf("stderr = %q, want %q", errOut, wantErr)
	}
	if after := cli.GitBugRefs(t, dir); after != before {
		t.Errorf("git-bug refs changed by a refused move:\n%s\nwant\n%s", after, before)
	}
}

// A ref in git-bug's outdated id format is left as it is, and the summary
// says so, whether or not there is anything to import.
func TestUpgradePrintsOutdatedRefs(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	outdated := "refs/bugs/" + strings.Repeat("d", 40)
	git(t, dir, "update-ref", outdated, "refs/bugs/"+id)
	line := "Left as they are (git-bug's outdated id format): " + outdated + "\n"

	if got := mustRun(t, dir, "upgrade", "--copy"); got != "Imported 1 ticket and 1 identity.\n"+line+"No superpowers specs or plans.\n" {
		t.Errorf("summary = %q", got)
	}

	nothing := testrepo.New(t)
	id = gitbugtest.Ticket(t, nothing, "A", "")
	git(t, nothing, "update-ref", outdated, "refs/bugs/"+id)
	git(t, nothing, "update-ref", "-d", "refs/bugs/"+id)
	for _, ident := range strings.Fields(cli.GitBugRefs(t, nothing)) {
		if strings.HasPrefix(ident, "refs/identities/") {
			git(t, nothing, "update-ref", "-d", ident)
		}
	}
	if got := mustRun(t, nothing, "upgrade"); got != "No git-bug tickets to import.\n"+line+"No superpowers specs or plans.\n" {
		t.Errorf("nothing to import = %q", got)
	}
}

func TestUpgradeVerbTakesNoArguments(t *testing.T) {
	dir := testrepo.New(t)
	if _, _, code := run(t, dir, "upgrade", "--copy", "now"); code == 0 {
		t.Errorf("exit 0, want an error")
	}
}

// Imported open tickets get aliases at once, oldest first, in the one heal
// commit upgrade leaves behind.
func TestUpgradeGivesImportedOpenTicketsAliases(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "First open", "")
	gitbugtest.Ticket(t, dir, "Second open", "")
	closed := gitbugtest.Ticket(t, dir, "Closed one", "")
	gitbugtest.Close(t, dir, closed)

	mustRun(t, dir, "upgrade", "--copy")

	cmd := exec.Command("git", "log", "-1", "--format=%s", "refs/tasker/data")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	if subject := strings.TrimSpace(string(out)); subject != "tasker: heal" {
		t.Errorf("last board commit = %q, want %q", subject, "tasker: heal")
	}
	list := mustRun(t, dir, "list", "--color", "never")
	for _, row := range []string{"a1: ", "a2: "} {
		if !strings.Contains(list, row) {
			t.Errorf("list has no row starting %q:\n%s", row, list)
		}
	}
	if strings.Contains(list, closed[:7]) {
		t.Errorf("list shows the closed ticket:\n%s", list)
	}
	all := mustRun(t, dir, "list", "--all", "--color", "never")
	if !strings.Contains(all, closed[:7]+": [x] Closed one") {
		t.Errorf("list --all has no row for the closed ticket by short id:\n%s", all)
	}
}

func TestUpgradeTwiceKeepsAliases(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "First open", "")
	gitbugtest.Ticket(t, dir, "Second open", "")

	mustRun(t, dir, "upgrade", "--copy")
	before := mustRun(t, dir, "list", "--color", "never")
	mustRun(t, dir, "upgrade", "--copy")
	if after := mustRun(t, dir, "list", "--color", "never"); after != before {
		t.Errorf("list after a second upgrade:\n%s\nwant\n%s", after, before)
	}
}

func writeSuperpowers(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, "docs", "superpowers", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func seedSuperpowers(t *testing.T, dir string) {
	t.Helper()
	writeSuperpowers(t, dir, "specs/2026-12-20-a-design.md", "# A — design\n")
	writeSuperpowers(t, dir, "plans/2026-12-20-a.md", "# A Implementation Plan\n\n**Spec:** docs/superpowers/specs/2026-12-20-a-design.md\n")
}

var newStoryLine = regexp.MustCompile(`(?m)^  new story (\S+) A$`)

// The superpowers step runs with no git-bug tickets and reports what it made.
func TestUpgradeImportsSuperpowersFiles(t *testing.T) {
	dir := testrepo.New(t)
	seedSuperpowers(t, dir)

	out := mustRun(t, dir, "upgrade")

	for _, want := range []string{
		"No git-bug tickets to import.\n",
		"Superpowers: created 1 story and 1 plan task.\n",
		"File the new stories in a category: tasker move <ref> --cat <category>\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("out has no %q:\n%s", want, out)
		}
	}
	m := newStoryLine.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no new story line:\n%s", out)
	}
	if !regexp.MustCompile(`(?m)^  new plan task \S+ plan: a under ` + regexp.QuoteMeta(m[1]) + `$`).MatchString(out) {
		t.Errorf("no new plan task line under %s:\n%s", m[1], out)
	}
	if s := boardSubjects(t, dir); len(s) == 0 || s[0] != "tasker: upgrade superpowers" {
		t.Errorf("board subjects = %v", s)
	}
}

func TestUpgradeSuperpowersSecondRunSaysAlreadyOnTheBoard(t *testing.T) {
	dir := testrepo.New(t)
	seedSuperpowers(t, dir)
	mustRun(t, dir, "upgrade")
	before := boardSubjects(t, dir)

	out := mustRun(t, dir, "upgrade")

	want := "No git-bug tickets to import.\nSuperpowers: nothing to import (2 files already on the board).\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	if after := boardSubjects(t, dir); len(after) != len(before) {
		t.Errorf("a second run committed: %v", after[:len(after)-len(before)])
	}
}

func TestUpgradeWithoutSuperpowersSaysSo(t *testing.T) {
	dir := testrepo.New(t)
	if out := mustRun(t, dir, "upgrade"); out != "No git-bug tickets to import.\nNo superpowers specs or plans.\n" {
		t.Errorf("out = %q", out)
	}
}

func TestUpgradeReportsLabelledAndUnlinkedPlans(t *testing.T) {
	dir := testrepo.New(t)
	writeSuperpowers(t, dir, "specs/s.md", "# S\n")
	writeSuperpowers(t, dir, "specs/done/d.md", "# D\n")
	writeSuperpowers(t, dir, "plans/p1.md", "# P1\n\n**Spec:** d.md\n")
	writeSuperpowers(t, dir, "plans/p2.md", "# P2\n")
	ref := refOf(t, mustRun(t, dir, "new", "Story", "--desc", "Spec: s.md"), "created")

	out := mustRun(t, dir, "upgrade")

	for _, want := range []string{
		"Superpowers: created 2 stories and 2 plan tasks, labelled 1 task.\n",
		"  labelled " + ref + " #spec\n",
		"Plans whose spec is in done/: p1.md\n",
		"Plans with no spec file: p2.md\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("out has no %q:\n%s", want, out)
		}
	}
}

func TestUpgradeSuperpowersOnlyLabels(t *testing.T) {
	dir := testrepo.New(t)
	writeSuperpowers(t, dir, "specs/s.md", "# S\n")
	ref := refOf(t, mustRun(t, dir, "new", "Story", "--desc", "Spec: s.md"), "created")

	out := mustRun(t, dir, "upgrade")

	want := "No git-bug tickets to import.\nSuperpowers: labelled 1 task.\n  labelled " + ref + " #spec\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

func TestUpgradeReportsSkippedFileNames(t *testing.T) {
	dir := testrepo.New(t)
	writeSuperpowers(t, dir, "specs/my spec.md", "# Mine\n")

	out := mustRun(t, dir, "upgrade")

	want := "No git-bug tickets to import.\nSuperpowers: nothing to import.\nSkipped (tasker cannot cite these file names): \"my spec.md\"\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}
