package cli_test

import (
	"math/rand"
	"os/exec"
	"sort"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

// syncRemote is a bare repository for the clones to sync with.
func syncRemote(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "--bare", "--quiet")
	return dir
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// syncClone is a repository whose origin is remote.
func syncClone(t *testing.T, remote string) string {
	t.Helper()
	dir := testrepo.New(t)
	gitIn(t, dir, "remote", "add", "origin", remote)
	return dir
}

// newTask creates a task and returns its alias/id as view prints it, and
// its full id.
func newTask(t *testing.T, dir, title string) (ref, id string) {
	t.Helper()
	alias := refOf(t, mustRun(t, dir, "new", title), "created")
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	for _, tk := range a.Board().Tasks {
		if tk.Alias == alias {
			return alias + "/" + tk.ID[:7], tk.ID
		}
	}
	t.Fatalf("task %s not found", alias)
	return "", ""
}

func TestSyncSendsAndReceives(t *testing.T) {
	t.Parallel()

	remote := syncRemote(t)
	a, b := syncClone(t, remote), syncClone(t, remote)
	ref, _ := newTask(t, a, "One")

	if got, want := mustRun(t, a, "sync"), "Synced with origin: sent 1 task.\n"; got != want {
		t.Errorf("A sync = %q, want %q", got, want)
	}
	if got, want := mustRun(t, b, "sync"), "Synced with origin: received 1 task.\n  received  "+ref+"  One\n"; got != want {
		t.Errorf("B sync = %q, want %q", got, want)
	}
	if got, want := mustRun(t, b, "sync"), "Up to date with origin.\n"; got != want {
		t.Errorf("B sync again = %q, want %q", got, want)
	}
}

func TestSyncTwoTasksPlural(t *testing.T) {
	t.Parallel()

	a := syncClone(t, syncRemote(t))
	r1, _ := newTask(t, a, "One")
	r2, _ := newTask(t, a, "Two")
	got := mustRun(t, a, "sync", "--verbose")
	lines := []string{"  sent      " + r1 + "  One", "  sent      " + r2 + "  Two"}
	sort.Strings(lines)
	if want := "Synced with origin: sent 2 tasks.\n" + strings.Join(lines, "\n") + "\n"; got != want {
		t.Errorf("sync = %q, want %q", got, want)
	}
}

func TestSyncReportsCategoryOnlyChange(t *testing.T) {
	t.Parallel()

	a := syncClone(t, syncRemote(t))
	mustRun(t, a, "cat", "new", "Work")
	if got, want := mustRun(t, a, "sync"), "Synced with origin: sent 1 category.\n"; got != want {
		t.Errorf("sync = %q, want %q", got, want)
	}
}

func TestSyncNeedsNewer(t *testing.T) {
	t.Parallel()

	remote := syncRemote(t)
	a, b := syncClone(t, remote), syncClone(t, remote)
	newTask(t, a, "A")
	testrepo.MakeNewerIdentity(t, a, identityID(t, a))
	gitIn(t, a, "push", "origin", "refs/tasker/data:refs/tasker/data")

	_, errOut, code := run(t, b, "sync")
	want := "tasker: origin's board needs a newer tasker; upgrade tasker and sync again\n"
	if code != 1 || errOut != want {
		t.Errorf("exit %d, stderr %q; want exit 1, %q", code, errOut, want)
	}
}

// identityID is the id of the one identity on dir's board.
func identityID(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "ls-tree", "--name-only", "refs/tasker/data:identities")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	prefix := strings.Fields(string(out))[0]
	cmd = exec.Command("git", "ls-tree", "--name-only", "refs/tasker/data:identities/"+prefix)
	cmd.Dir = dir
	out, err = cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(out))[0]
}

func TestSyncNoRemote(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, errOut, code := run(t, dir, "sync")
	if code != 1 || !strings.Contains(errOut, "has no remote to sync with") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestSyncHelp(t *testing.T) {
	t.Parallel()

	out := mustRun(t, testrepo.New(t), "sync", "--help")
	for _, want := range []string{"--remote", "--verbose", "--status", "tasker.sync.remote",
		"are merged, task by task", "nothing is sent"} {
		if !strings.Contains(out, want) {
			t.Errorf("sync --help lacks %q:\n%s", want, out)
		}
	}
	if out := mustRun(t, testrepo.New(t), "--help"); !strings.Contains(out, "Share the board with a remote: send, receive, merge") {
		t.Errorf("tasker --help lacks the sync line:\n%s", out)
	}
}

// Two clones that both changed the board since they last matched are merged
// and the merge is sent.
// newTaskSeeded is newTask with the alias drawn from seed: two clones that
// draw the same alias would make the sync give one of the tasks another.
func newTaskSeeded(t *testing.T, dir, title string, seed int64) (ref string) {
	t.Helper()
	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(seed)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	c, err := a.Create(title, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	return c.Task.Alias + "/" + c.Task.ID[:7]
}

func TestSyncMergesForReal(t *testing.T) {
	t.Parallel()

	remote := syncRemote(t)
	a, b := syncClone(t, remote), syncClone(t, remote)
	newTaskSeeded(t, a, "Shared", 1)
	mustRun(t, a, "sync")
	mustRun(t, b, "sync")
	refA := newTaskSeeded(t, a, "From A", 2)
	mustRun(t, a, "sync")
	newTaskSeeded(t, b, "From B", 3)

	got := mustRun(t, b, "sync")
	want := "Synced with origin: received 1 task, sent 1 task.\n  received  " + refA + "  From A\n"
	if got != want {
		t.Errorf("B sync = %q, want %q", got, want)
	}
	if got := mustRun(t, a, "sync"); !strings.HasPrefix(got, "Synced with origin: received 1 task.\n") {
		t.Errorf("A sync = %q, want B's task received", got)
	}
}

func TestSyncStatus(t *testing.T) {
	t.Parallel()

	a := syncClone(t, syncRemote(t))
	want := func(want string, args ...string) {
		t.Helper()
		if got := mustRun(t, a, append([]string{"sync", "--status"}, args...)...); got != want {
			t.Errorf("sync --status %v = %q, want %q", args, got, want)
		}
	}
	want("Nothing to send to origin.\n")
	r1, _ := newTask(t, a, "One")
	r2, _ := newTask(t, a, "Two")
	want("Never synced with origin: 2 tasks not sent.\n")
	lines := []string{"  " + r1 + "  One", "  " + r2 + "  Two"}
	sort.Strings(lines)
	want("Never synced with origin: 2 tasks not sent.\n"+strings.Join(lines, "\n")+"\n", "-v")
	mustRun(t, a, "sync")
	want("Nothing to send to origin.\n")
	mustRun(t, a, "start", r1)
	want("1 task not sent to origin.\n", "--remote", "origin")
	mustRun(t, a, "cat", "new", "Work")
	want("1 task and 1 category not sent to origin.\n")
}

func TestSyncStatusNoRemote(t *testing.T) {
	t.Parallel()

	_, errOut, code := run(t, testrepo.New(t), "sync", "--status")
	if code != 1 || !strings.Contains(errOut, "has no remote to sync with") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// The two commands a refused sync prints are run as printed.
func TestSyncOldTicketsPrintedCommandsWork(t *testing.T) {
	t.Parallel()

	remote := syncRemote(t)
	old := syncClone(t, remote)
	ticket := gitbugtest.Ticket(t, old, "Old ticket", "")
	gitIn(t, old, "push", "--quiet", "origin", "refs/bugs/*:refs/bugs/*", "refs/identities/*:refs/identities/*")

	dir := syncClone(t, remote)
	newTask(t, dir, "New task")
	_, errOut, code := run(t, dir, "sync")
	var cmds []string
	for _, line := range strings.Split(errOut, "\n") {
		if c, ok := strings.CutPrefix(line, "  "); ok {
			cmds = append(cmds, strings.ReplaceAll(c, `"`, ""))
		}
	}
	if code != 1 || len(cmds) != 2 {
		t.Fatalf("exit %d, commands %q, stderr:\n%s", code, cmds, errOut)
	}
	gitIn(t, dir, strings.Fields(cmds[0])[1:]...)
	mustRun(t, dir, strings.Fields(cmds[1])[1:]...)

	if out := mustRun(t, dir, "sync"); !strings.HasPrefix(out, "Synced with origin: sent 2 tasks.") {
		t.Errorf("sync after the import = %q", out)
	}
	if out := mustRun(t, dir, "view", ticket); !strings.Contains(out, "Old ticket") {
		t.Errorf("view = %q, want the imported ticket", out)
	}
}
