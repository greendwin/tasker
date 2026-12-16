package cli_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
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
	defer a.Close()
	for _, tk := range a.Board().Tasks {
		if tk.Alias == alias {
			return alias + "/" + tk.ID[:7], tk.ID
		}
	}
	t.Fatalf("task %s not found", alias)
	return "", ""
}

func TestSyncSendsAndReceives(t *testing.T) {
	remote := syncRemote(t)
	a, b := syncClone(t, remote), syncClone(t, remote)
	ref, _ := newTask(t, a, "One")

	if got, want := mustRun(t, a, "sync"), "Sent 1 task to origin: "+ref+".\n"; got != want {
		t.Errorf("A sync = %q, want %q", got, want)
	}
	if got, want := mustRun(t, b, "sync"), "Received 1 task from origin: "+ref+".\n"; got != want {
		t.Errorf("B sync = %q, want %q", got, want)
	}
	if got, want := mustRun(t, b, "sync"), "Up to date with origin.\n"; got != want {
		t.Errorf("B sync again = %q, want %q", got, want)
	}
}

func TestSyncTwoTasksPlural(t *testing.T) {
	a := syncClone(t, syncRemote(t))
	r1, _ := newTask(t, a, "One")
	r2, _ := newTask(t, a, "Two")
	got := mustRun(t, a, "sync")
	w1, w2 := r1+", "+r2, r2+", "+r1
	if got != "Sent 2 tasks to origin: "+w1+".\n" && got != "Sent 2 tasks to origin: "+w2+".\n" {
		t.Errorf("sync = %q", got)
	}
}

func TestSyncReportsCategoryOnlyChange(t *testing.T) {
	a := syncClone(t, syncRemote(t))
	mustRun(t, a, "cat", "new", "Work")
	if got, want := mustRun(t, a, "sync"), "Sent 1 category to origin.\n"; got != want {
		t.Errorf("sync = %q, want %q", got, want)
	}
}

func TestSyncDivergedMessage(t *testing.T) {
	remote := syncRemote(t)
	a, b := syncClone(t, remote), syncClone(t, remote)
	_, aID := newTask(t, a, "A")
	mustRun(t, a, "sync")
	bRef, _ := newTask(t, b, "B")

	out, errOut, code := run(t, b, "sync")
	want := "tasker: this board and origin's have both changed since they last matched.\n" +
		"  here only:   1 task (" + bRef + ")\n" +
		"  origin only: 1 task (" + aID[:7] + ")\n" +
		"Merging diverged boards is not built yet. Bring the changes on one side over to the\n" +
		"other by hand, or keep working on one side until sync can merge. Nothing was changed.\n"
	if code != 1 || out != "" || !strings.HasSuffix(errOut, want) || strings.Count(errOut, "tasker:") != 1 {
		t.Errorf("exit %d, stdout %q, stderr %q; want exit 1, stderr %q", code, out, errOut, want)
	}
}

func TestSyncNeedsNewer(t *testing.T) {
	remote := syncRemote(t)
	a, b := syncClone(t, remote), syncClone(t, remote)
	newTask(t, a, "A")
	testrepo.MakeNewerIdentity(t, a, identityID(t, a))
	gitIn(t, a, "push", "origin", "refs/tasker/data:refs/tasker/data")

	_, errOut, code := run(t, b, "sync")
	want := "tasker: origin's board needs a newer tasker; upgrade tasker and sync again\n"
	// git's own fetch report may come first on stderr.
	if code != 1 || !strings.HasSuffix(errOut, want) {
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
	dir := testrepo.New(t)
	_, errOut, code := run(t, dir, "sync")
	if code != 1 || !strings.Contains(errOut, "has no remote to sync with") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestSyncHelp(t *testing.T) {
	out := mustRun(t, testrepo.New(t), "sync", "--help")
	for _, want := range []string{"--remote", "tasker.sync.remote", "diverged"} {
		if !strings.Contains(out, want) {
			t.Errorf("sync --help lacks %q:\n%s", want, out)
		}
	}
}
