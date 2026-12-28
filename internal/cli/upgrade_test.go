package cli_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/dottasker"
	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestUpgradeNothingToImport(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	if out := mustRun(t, dir, "upgrade", "--copy"); out != "No git-bug tickets to import.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n" {
		t.Errorf("out = %q", out)
	}
	// Nothing to import asks nothing, flag or not.
	if out := mustRun(t, dir, "upgrade"); out != "No git-bug tickets to import.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n" {
		t.Errorf("out without a flag = %q", out)
	}
}

// Review Focus 3: imported tickets are root rows, closed ones marked done.
// A plain git-bug ticket carries no t:alias: label; the heal that follows the
// import gives each open one, and a closed one is addressed by its short id.
func TestUpgradeCopyEndToEnd(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "Open ticket", "")
	closed := gitbugtest.Ticket(t, dir, "Closed ticket", "")
	gitbugtest.Close(t, dir, closed)
	before := cli.GitBugRefs(t, dir)

	if out := mustRun(t, dir, "upgrade", "--copy"); out != "Imported 2 tickets and 1 identity.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n" {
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
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")

	out := mustRun(t, dir, "upgrade", "--move")
	backups, err := filepath.Glob(filepath.Join(dir, ".git", "tasker", "backup-*.bundle"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, %v; want one", backups, err)
	}
	const lead = "Deleted refs/bugs and refs/identities; backup in "
	m := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(lead) + `(.+\.bundle)\.$`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("out = %q, want a backup line", out)
	}
	printed := m[1]
	if realPath(t, printed) != realPath(t, backups[0]) {
		t.Errorf("backup printed as %q, want %q", printed, backups[0])
	}
	want := "Imported 1 ticket and 1 identity.\n" + lead + printed + ".\n" +
		"No .tasker/ to import.\nNo superpowers specs or plans.\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	if left := cli.GitBugRefs(t, dir); left != "" {
		t.Errorf("git-bug refs left after a move:\n%s", left)
	}
}

func TestUpgradeRefusesBothFlags(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

	dir := testrepo.New(t)
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "root")
	gitbugtest.Ticket(t, dir, "From the worktree", "")
	wt := filepath.Join(t.TempDir(), "wt")
	git(t, dir, "worktree", "add", "--quiet", wt)

	if out := mustRun(t, wt, "upgrade", "--copy"); out != "Imported 1 ticket and 1 identity.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n" {
		t.Errorf("out = %q", out)
	}
	if list := mustRun(t, dir, "list", "--color", "never"); !strings.Contains(list, "From the worktree") {
		t.Errorf("the main checkout's list lacks the ticket:\n%s", list)
	}
}

func TestUpgradeChangedTicketsRefuseTheMove(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	outdated := "refs/bugs/" + strings.Repeat("d", 40)
	git(t, dir, "update-ref", outdated, "refs/bugs/"+id)
	line := "Left as they are (git-bug's outdated id format): " + outdated + "\n"

	if got := mustRun(t, dir, "upgrade", "--copy"); got != "Imported 1 ticket and 1 identity.\n"+line+"No .tasker/ to import.\nNo superpowers specs or plans.\n" {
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
	if got := mustRun(t, nothing, "upgrade"); got != "No git-bug tickets to import.\n"+line+"No .tasker/ to import.\nNo superpowers specs or plans.\n" {
		t.Errorf("nothing to import = %q", got)
	}
}

func TestUpgradeVerbTakesNoArguments(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	if _, _, code := run(t, dir, "upgrade", "--copy", "now"); code == 0 {
		t.Errorf("exit 0, want an error")
	}
}

// Imported open tickets get aliases at once, oldest first, in the one heal
// commit upgrade leaves behind.
func TestUpgradeGivesImportedOpenTicketsAliases(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

	dir := testrepo.New(t)
	seedSuperpowers(t, dir)
	mustRun(t, dir, "upgrade")
	before := boardSubjects(t, dir)

	out := mustRun(t, dir, "upgrade")

	want := "No git-bug tickets to import.\nNo .tasker/ to import.\nSuperpowers: nothing to import (2 files already on the board).\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	if after := boardSubjects(t, dir); len(after) != len(before) {
		t.Errorf("a second run committed: %v", after[:len(after)-len(before)])
	}
}

func TestUpgradeWithoutSuperpowersSaysSo(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	if out := mustRun(t, dir, "upgrade"); out != "No git-bug tickets to import.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n" {
		t.Errorf("out = %q", out)
	}
}

func TestUpgradeReportsLabelledAndUnlinkedPlans(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

	dir := testrepo.New(t)
	writeSuperpowers(t, dir, "specs/s.md", "# S\n")
	ref := refOf(t, mustRun(t, dir, "new", "Story", "--desc", "Spec: s.md"), "created")

	out := mustRun(t, dir, "upgrade")

	want := "No git-bug tickets to import.\nNo .tasker/ to import.\nSuperpowers: labelled 1 task.\n  labelled " + ref + " #spec\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

func TestUpgradeReportsSkippedFileNames(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeSuperpowers(t, dir, "specs/my spec.md", "# Mine\n")

	out := mustRun(t, dir, "upgrade")

	want := "No git-bug tickets to import.\nNo .tasker/ to import.\nSuperpowers: nothing to import.\nSkipped (tasker cannot cite these file names): \"my spec.md\"\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

// copyFixtureTasker copies dottasker's fixture board into dir.
func copyFixtureTasker(t *testing.T, dir string) {
	t.Helper()
	copyTaskerTree(t, filepath.Join("..", "dottasker", "testdata", "board", ".tasker"), filepath.Join(dir, ".tasker"))
}

// copyTaskerTree copies the tree src to dst, byte for byte.
func copyTaskerTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// hashTree is a digest of every path and file content under root.
func hashTree(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		fmt.Fprintf(h, "%s\x00", filepath.ToSlash(rel))
		if !d.IsDir() {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			h.Write(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestUpgradeImportsDotTasker(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	copyFixtureTasker(t, dir)
	before := hashTree(t, filepath.Join(dir, ".tasker"))

	out := mustRun(t, dir, "upgrade", "--copy")

	if !strings.Contains(out, ".tasker: imported 13 tasks (8 open).\n") {
		t.Errorf("no import line:\n%s", out)
	}
	for _, row := range []string{
		`^    s02t01 → [0-9a-f]{7} Child$`,
		`^  s01 → [a-z]{1,2}[0-9] Basic story$`,
		`^File the new stories in a category: tasker move <ref> --cat <category>$`,
	} {
		if !regexp.MustCompile(`(?m)` + row).MatchString(out) {
			t.Errorf("no line matching %s:\n%s", row, out)
		}
	}
	if after := hashTree(t, filepath.Join(dir, ".tasker")); after != before {
		t.Errorf(".tasker/ changed by the import")
	}
}

// A parent recorded done over an open subtask is pulled back, and the report
// names it.
func TestUpgradeDotTaskerNamesPulledBackTasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	path := filepath.Join(dir, ".tasker", "s05-x.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	text := "---\nid: s05\nstatus: done\n---\n\n# X\n\n## Subtasks\n\n- [ ] s05t01: open\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}

	out := mustRun(t, dir, "upgrade", "--copy")

	if !regexp.MustCompile(`(?m)^  [a-z]{1,2}[0-9] X: recorded ahead of its subtasks, now in-progress$`).MatchString(out) {
		t.Errorf("no pull-back line:\n%s", out)
	}
}

// A rerun with old tasks the board lacks does not call the import done.
func TestUpgradeDotTaskerRerunNamesTheMissing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	copyFixtureTasker(t, dir)
	mustRun(t, dir, "upgrade", "--copy")
	for _, id := range []string{"s11", "s12"} {
		text := "---\nid: " + id + "\nstatus: pending\n---\n\n# New after import\n"
		if err := os.WriteFile(filepath.Join(dir, ".tasker", id+"-new.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out := mustRun(t, dir, "upgrade", "--copy")

	want := ".tasker: the import is incomplete: 13 tasks are on the board, 2 are not: s11, s12. Nothing changed.\n" +
		"  Left out by an interrupted import, or changed in .tasker/ or on the board since.\n" +
		"  tasker upgrade does not add them: create the ones you need with tasker new.\n"
	if !strings.Contains(out, want) || strings.Contains(out, "already imported") {
		t.Errorf("rerun:\n%s\nwant\n%s", out, want)
	}
	if !strings.Contains(out, "s02 → ") {
		t.Errorf("rerun lacks the table:\n%s", out)
	}
}

func TestUpgradeDotTaskerRerun(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	copyFixtureTasker(t, dir)
	first := mustRun(t, dir, "upgrade", "--copy")
	subjects := boardSubjects(t, dir)

	second := mustRun(t, dir, "upgrade", "--copy")

	if !strings.Contains(second, ".tasker: already imported (13 tasks), nothing changed.\n") {
		t.Errorf("second run:\n%s", second)
	}
	rows := func(s string) []string {
		var r []string
		for _, l := range strings.Split(s, "\n") {
			if strings.Contains(l, " → ") {
				r = append(r, l)
			}
		}
		return r
	}
	if a, b := rows(first), rows(second); len(a) != 13 || !slices.Equal(a, b) {
		t.Errorf("rows differ between runs:\n%v\n%v", a, b)
	}
	if after := boardSubjects(t, dir); len(after) != len(subjects) {
		t.Errorf("a rerun committed: %v", after[:len(after)-len(subjects)])
	}
}

func TestUpgradeDotTaskerProblems(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	copyFixtureTasker(t, dir)
	bad := filepath.Join(dir, ".tasker", "s01-basic.md")
	if err := os.WriteFile(bad, []byte("no title heading here\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, errOut, code := run(t, dir, "upgrade", "--copy")

	if code == 0 {
		t.Errorf("exit 0, want an error")
	}
	if !strings.Contains(errOut, "s01-basic.md") {
		t.Errorf("stderr does not name the file:\n%s", errOut)
	}
	if strings.Contains(out, ".tasker: imported") || strings.Contains(out, ".tasker: already") {
		t.Errorf("success line on a malformed tree:\n%s", out)
	}
}

// The real mcp-tasker board imports without problems, one task per old id.
func TestUpgradeReferenceBoard(t *testing.T) {
	t.Parallel()

	root := os.Getenv("TASKER_REFERENCE_BOARD")
	if root == "" {
		root = filepath.Join("..", "..", "references", "mcp-tasker")
	}
	if _, err := os.Stat(filepath.Join(root, ".tasker")); err != nil {
		t.Skipf("no reference board at %s", root)
	}
	tree, err := dottasker.Read(root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	want := 0
	for _, r := range tree.Roots {
		r.Walk(func(*dottasker.Task, int) { want++ })
	}
	dir := testrepo.New(t)
	// The import leaves more than git's 6700 loose objects, which makes git
	// start a detached `gc --auto` that is still writing to .git when the
	// test's TempDir cleanup runs.
	git(t, dir, "config", "gc.auto", "0")
	copyTaskerTree(t, filepath.Join(root, ".tasker"), filepath.Join(dir, ".tasker"))

	out := mustRun(t, dir, "upgrade", "--copy")

	at := strings.Index(out, ".tasker: ")
	if at < 0 {
		t.Fatalf("no .tasker: line in:\n%s", out)
	}
	first, _, _ := strings.Cut(strings.SplitN(out[at:], "\n", 2)[0], " (")
	if wantLine := fmt.Sprintf(".tasker: imported %d tasks", want); !strings.HasPrefix(first, wantLine) {
		t.Errorf("import line %q, want it to start %q", first, wantLine)
	}
	if again := mustRun(t, dir, "upgrade", "--copy"); !strings.Contains(again, ".tasker: already imported") {
		t.Errorf("second run:\n%s", again)
	}
}

// An import that lands while the heal cannot write (no identity) says how to
// finish it, and the rerun, which imports nothing, does write the heal.
func TestUpgradeRerunHealsAfterAFailedHeal(t *testing.T) {
	t.Parallel()

	dir := testrepo.NewBare(t)
	setIdentity := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"config"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git config %v: %v\n%s", args, err, out)
		}
	}
	setIdentity("user.name", "Test")
	setIdentity("user.email", "test@example.com")
	gitbugtest.Ticket(t, dir, "Open ticket", "")
	// A clone with the tickets but no setup: no identity for tasker's writes.
	setIdentity("--unset", "user.name")
	setIdentity("--unset", "user.email")
	setIdentity("--unset-all", "git-bug.identity")

	_, errOut, code := run(t, dir, "upgrade", "--copy")
	if code == 0 || !strings.Contains(errOut, "The import landed; run tasker upgrade again") {
		t.Fatalf("exit %d, stderr:\n%s", code, errOut)
	}

	setIdentity("user.name", "Test")
	setIdentity("user.email", "test@example.com")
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
}

// unidentifiedClone is a repo with one open git-bug ticket whose git
// identity can be set and unset again: the tasker heal cannot write without one.
func unidentifiedClone(t *testing.T) (dir string, setIdentity func(args ...string)) {
	t.Helper()
	dir = testrepo.NewBare(t)
	setIdentity = func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"config"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git config %v: %v\n%s", args, err, out)
		}
	}
	setIdentity("user.name", "Test")
	setIdentity("user.email", "test@example.com")
	gitbugtest.Ticket(t, dir, "Open ticket", "")
	setIdentity("--unset", "user.name")
	setIdentity("--unset", "user.email")
	setIdentity("--unset-all", "git-bug.identity")
	return dir, setIdentity
}

// A heal that fails when there was nothing to import does not claim that an
// import landed.
func TestUpgradeNoTicketsHealFailureClaimsNoImport(t *testing.T) {
	t.Parallel()

	dir, _ := unidentifiedClone(t)
	// The move lands and deletes refs/bugs; its heal cannot write.
	if _, errOut, code := run(t, dir, "upgrade", "--move"); code == 0 || !strings.Contains(errOut, "The import landed") {
		t.Fatalf("move: exit %d, stderr:\n%s", code, errOut)
	}

	_, errOut, code := run(t, dir, "upgrade", "--move")
	if code == 0 {
		t.Fatalf("rerun succeeded, want the heal failure")
	}
	if strings.Contains(errOut, "The import landed") {
		t.Errorf("stderr claims an import:\n%s", errOut)
	}
}

// Refusing to ask without a terminal still saves the aliases an earlier
// import left unsaved.
func TestUpgradeCannotAskStillHeals(t *testing.T) {
	t.Parallel()

	dir, setIdentity := unidentifiedClone(t)
	if _, _, code := run(t, dir, "upgrade", "--copy"); code == 0 {
		t.Fatal("copy without an identity succeeded, want the heal failure")
	}
	setIdentity("user.name", "Test")
	setIdentity("user.email", "test@example.com")

	_, errOut, code := run(t, dir, "upgrade")
	if code == 0 || !strings.Contains(errOut, "cannot ask here") {
		t.Fatalf("exit %d, stderr:\n%s", code, errOut)
	}
	cmd := exec.Command("git", "log", "-1", "--format=%s", "refs/tasker/data")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	if subject := strings.TrimSpace(string(out)); subject != "tasker: heal" {
		t.Errorf("last board commit = %q, want %q", subject, "tasker: heal")
	}
}

// When the refusal and a heal failure both apply, the refusal line, which says
// what to do, comes first.
func TestUpgradeCannotAskNamesTheRefusalBeforeTheHealFailure(t *testing.T) {
	t.Parallel()

	dir, _ := unidentifiedClone(t)
	if _, _, code := run(t, dir, "upgrade", "--copy"); code == 0 {
		t.Fatal("copy without an identity succeeded, want the heal failure")
	}

	_, errOut, code := run(t, dir, "upgrade")
	refusal := strings.Index(errOut, "cannot ask here")
	heal := strings.Index(errOut, "unable to auto-detect")
	if code == 0 || refusal < 0 || heal < 0 {
		t.Fatalf("exit %d, want both lines in stderr:\n%s", code, errOut)
	}
	if refusal > heal {
		t.Errorf("the heal failure comes before the refusal:\n%s", errOut)
	}
}

// A move that finds an earlier bundle (a rerun after an interrupted move)
// names it next to the new one.
func TestUpgradeMoveNamesEarlierBackups(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	folder := filepath.Join(dir, ".git", "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	earlier := filepath.Join(folder, "backup-20260101-000000.bundle")
	if err := os.WriteFile(earlier, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	out := mustRun(t, dir, "upgrade", "--move")
	const lead = "Earlier backups beside it: "
	var printed string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, lead) {
			printed = strings.TrimPrefix(line, lead)
		}
	}
	if printed == "" || realPath(t, printed) != realPath(t, earlier) {
		t.Errorf("out = %q, want a line %q", out, lead+earlier)
	}
}

// realPath is p with symlinks (macOS /var, Windows 8.3 names) resolved and
// cleaned, so two spellings of one file compare equal.
func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(r)
}
