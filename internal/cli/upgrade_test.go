package cli_test

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

// oldStorageRepo is a repository on the old storage, whatever
// TASKER_TEST_STORAGE says.
func oldStorageRepo(t *testing.T) string {
	t.Helper()
	dir := testrepo.New(t)
	cmd := exec.Command("git", "config", "--unset-all", "tasker.storage")
	cmd.Dir = dir
	_ = cmd.Run() // exit 5: the key was not set
	return dir
}

// commentOnOld adds a comment to the task id through git-bug's own cache.
func commentOnOld(t *testing.T, dir, id, text string) {
	t.Helper()
	if err := gitbug.AddCommentOnOldStorageForTest(dir, id, text); err != nil {
		t.Fatal(err)
	}
}

func TestUpgradeEndToEnd(t *testing.T) {
	dir := oldStorageRepo(t)
	mustRun(t, dir, "cat", "new", "backend")
	story := refOf(t, mustRun(t, dir, "new", "Build authentication", "--cat", "backend"), "created")
	mustRun(t, dir, "add", story, "Design login flow")
	mustRun(t, dir, "add", story, "Write the tokens")
	r := boardOf(t, dir)
	commentOnOld(t, dir, r.Roots[0].ID, "a note")

	listBefore := mustRun(t, dir, "list", "--all")
	viewBefore := mustRun(t, dir, "view", story)
	catBefore := mustRun(t, dir, "cat", "list")

	out := mustRun(t, dir, "upgrade")
	if !strings.HasPrefix(out, "Upgraded 3 tasks, 1 category and 1 identity onto the board.\n") {
		t.Errorf("summary = %q", out)
	}
	if !strings.Contains(out, "Backup: "+filepath.Join(dir, ".git", "tasker")) {
		t.Errorf("summary names no backup:\n%s", out)
	}
	if strings.Contains(out, "Tracking boards") {
		t.Errorf("summary names tracking boards with no remotes:\n%s", out)
	}

	for name, args := range map[string][]string{
		"list": {"list", "--all"}, "view": {"view", story}, "cat": {"cat", "list"},
	} {
		got := mustRun(t, dir, args...)
		want := map[string]string{"list": listBefore, "view": viewBefore, "cat": catBefore}[name]
		if got != want {
			t.Errorf("%s changed by the upgrade:\n--- before\n%s\n--- after\n%s", name, want, got)
		}
	}

	if again := mustRun(t, dir, "upgrade"); again != "Already on the board.\n" {
		t.Errorf("second upgrade = %q", again)
	}
}

func TestUpgradeVerbNothingToUpgrade(t *testing.T) {
	dir := oldStorageRepo(t)
	if out := mustRun(t, dir, "upgrade"); out != "Nothing to upgrade.\n" {
		t.Errorf("out = %q", out)
	}
}

func TestUpgradeVerbTakesNoArguments(t *testing.T) {
	dir := oldStorageRepo(t)
	var out, errBuf bytes.Buffer
	if code := cli.Run([]string{"upgrade", "now"}, &out, &errBuf, dir); code == 0 {
		t.Errorf("exit 0, want an error")
	}
}

func TestUpgradeRefusesABoardBesideOldRefs(t *testing.T) {
	dir := oldStorageRepo(t)
	mustRun(t, dir, "new", "Old")
	mustRun(t, dir, "upgrade")
	mustRun(t, dir, "new", "On the board")
	stray := "refs/bugs/" + strings.Repeat("a", 64)
	c := exec.Command("git", "update-ref", stray, "refs/tasker/data")
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var out, errBuf bytes.Buffer
	if code := cli.Run([]string{"upgrade"}, &out, &errBuf, dir); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if msg := errBuf.String(); !strings.HasPrefix(msg, "tasker: ") || strings.Contains(msg, "tasker: tasker: ") ||
		!strings.Contains(msg, stray) || out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q", msg, out.String())
	}
}

func TestUpgradeVerbResumedRunNamesTheEarlierBackup(t *testing.T) {
	dir := oldStorageRepo(t)
	mustRun(t, dir, "new", "Old")
	restore := gitbug.SetUpgradeStepForTest(func(step string) error {
		if step == "switch" {
			return errors.New("interrupted")
		}
		return nil
	})
	var out, errBuf bytes.Buffer
	if code := cli.Run([]string{"upgrade"}, &out, &errBuf, dir); code != 1 {
		t.Fatalf("interrupted upgrade: exit %d", code)
	}
	restore()

	got := mustRun(t, dir, "upgrade")
	folder := filepath.Join(dir, ".git", "tasker")
	if want := "Backup: " + folder + " (from the earlier run)\n"; !strings.HasSuffix(got, want) {
		t.Errorf("resumed summary = %q, want it to end with %q", got, want)
	}
	if strings.Contains(got, "<gitdir>") {
		t.Errorf("summary has a literal <gitdir>: %q", got)
	}
}

// A rerun that only finishes a run stopped after its delete says so, and
// names the earlier run's backup.
func TestUpgradeVerbFinishesAnInterruptedRun(t *testing.T) {
	dir := oldStorageRepo(t)
	mustRun(t, dir, "new", "Old")
	restore := gitbug.SetUpgradeStepForTest(func(step string) error {
		if step == "delete" {
			return errors.New("interrupted")
		}
		return nil
	})
	var out, errBuf bytes.Buffer
	if code := cli.Run([]string{"upgrade"}, &out, &errBuf, dir); code != 1 {
		t.Fatalf("interrupted upgrade: exit %d", code)
	}
	restore()

	got := mustRun(t, dir, "upgrade")
	want := "Finished the upgrade onto the board.\n" +
		"Backup: " + filepath.Join(dir, ".git", "tasker") + " (from the earlier run)\n"
	if got != want {
		t.Errorf("finishing run = %q, want %q", got, want)
	}
	if again := mustRun(t, dir, "upgrade"); again != "Already on the board.\n" {
		t.Errorf("next run = %q", again)
	}
}

// A ref in git-bug's outdated id format is left as it is, and the summary
// says so.
func TestUpgradePrintsOutdatedRefs(t *testing.T) {
	dir := oldStorageRepo(t)
	mustRun(t, dir, "new", "Old")
	outdated := "refs/bugs/" + strings.Repeat("d", 40)
	head, err := exec.Command("git", "-C", dir, "for-each-ref", "--count=1", "--format=%(objectname)", "refs/bugs/").Output()
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "update-ref", outdated, strings.TrimSpace(string(head))).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	got := mustRun(t, dir, "upgrade")
	if want := "Left as they are (git-bug's outdated id format): " + outdated + "\n"; !strings.HasSuffix(got, want) {
		t.Errorf("summary = %q, want it to end with %q", got, want)
	}
}
