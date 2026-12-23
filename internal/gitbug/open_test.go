package gitbug_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

// gitOut runs git in dir and returns its trimmed output.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return strings.TrimSpace(gitRaw(t, dir, args...))
}

// gitRaw runs git in dir and returns its output exactly as printed.
func gitRaw(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// refExists reports whether ref exists in the repository at dir.
func refExists(t *testing.T, dir, ref string) bool {
	t.Helper()
	cmd := exec.Command("git", "show-ref", "--verify", "--quiet", ref)
	cmd.Dir = dir
	return cmd.Run() == nil
}

func openRepo(t *testing.T, dir string) *gitbug.Repo {
	t.Helper()
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return r
}

func create(t *testing.T, dir, title string, labels ...string) string {
	t.Helper()
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	id, err := r.Create(title, "", labels)
	if err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
	return id
}

func TestBoardRoundTripsThroughOpen(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story := create(t, dir, "Story")
	sub := create(t, dir, "Subtask", "t:parent:"+story)

	r := openRepo(t, dir)
	defer closeRepo(t, r)
	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 2 {
		t.Fatalf("snapshots = %v, want 2", snaps)
	}
	if got := snapshotOf(t, r, story).Title; got != "Story" {
		t.Errorf("story title = %q", got)
	}
	s := snapshotOf(t, r, sub)
	if s.Title != "Subtask" || !sameLabels(s.Labels, []string{"t:parent:" + story}) {
		t.Errorf("subtask = %+v, want its parent link to %s", s, story)
	}
}

func TestBoardCommitsAreOneChain(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	id, err := r.Create("Task", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetLabels(id, []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.SetClosed(id, true); err != nil {
		t.Fatal(err)
	}

	subjects := strings.Split(gitOut(t, dir, "log", "--all", "--format=%s"), "\n")
	count, err := strconv.Atoi(gitOut(t, dir, "rev-list", "--count", "refs/tasker/data"))
	if err != nil {
		t.Fatal(err)
	}
	if len(subjects) != count {
		t.Errorf("git log --all has %d commits, refs/tasker/data %d:\n%s",
			len(subjects), count, strings.Join(subjects, "\n"))
	}
	for _, s := range subjects {
		if !strings.HasPrefix(s, "tasker: ") {
			t.Errorf("commit subject %q does not start with \"tasker: \"", s)
		}
	}
}

func TestConcurrentEditsOfOneTaskBothLand(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := create(t, dir, "Shared")

	handles := []*gitbug.Repo{openRepo(t, dir), openRepo(t, dir)}
	for _, h := range handles {
		defer closeRepo(t, h)
	}
	const perWriter = 10
	label := func(w, i int) string { return fmt.Sprintf("w%d-%d", w, i) }

	var wg sync.WaitGroup
	errs := make([]error, len(handles))
	for w, h := range handles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range perWriter {
				if err := h.SetLabels(id, []string{label(w, i)}, nil); err != nil {
					errs[w] = err
					return
				}
			}
		}()
	}
	wg.Wait()
	for w, err := range errs {
		if err != nil {
			t.Fatalf("writer %d: %v", w, err)
		}
	}

	for w, h := range handles {
		own := labelsOf(t, h, id)
		for i := range perWriter {
			if !contains(own, label(w, i)) {
				t.Errorf("handle %d does not see its own label %s: %v", w, label(w, i), own)
			}
		}
	}

	fresh := openRepo(t, dir)
	defer closeRepo(t, fresh)
	all := labelsOf(t, fresh, id)
	if len(all) != len(handles)*perWriter {
		t.Errorf("fresh Open sees %d labels, want %d: %v", len(all), len(handles)*perWriter, all)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// git-bug's refs beside the board are git-bug's data, which tasker leaves
// alone: the board opens with them there, before and after its first write.
func TestOpenBoardBesideGitBugRefs(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "In git-bug", "")
	git(t, dir, "update-ref", "refs/remotes/origin/bugs/"+id, "refs/bugs/"+id)

	r := openRepo(t, dir)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	create(t, dir, "On the board")
	r = openRepo(t, dir)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if !refExists(t, dir, "refs/bugs/"+id) {
		t.Errorf("refs/bugs/%s is gone", id)
	}
}

func TestBoardIsSharedByWorktrees(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	git(t, dir, "commit", "--allow-empty", "--quiet", "-m", "init")
	first := create(t, dir, "From main")
	before := gitOut(t, dir, "rev-parse", "refs/tasker/data")

	wt := filepath.Join(t.TempDir(), "wt")
	git(t, dir, "worktree", "add", "--quiet", wt)
	second := create(t, wt, "From worktree")

	if got := gitOut(t, dir, "rev-parse", "refs/tasker/data^"); got != before {
		t.Errorf("the worktree's board commit has parent %s, want the previous tip %s", got, before)
	}
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	if snapshotOf(t, r, second).Title != "From worktree" || snapshotOf(t, r, first).Title != "From main" {
		t.Error("the main worktree does not see both tasks")
	}
	private := gitOut(t, wt, "rev-parse", "--absolute-git-dir")
	if _, err := os.Stat(filepath.Join(private, "tasker")); !os.IsNotExist(err) {
		t.Errorf("the worktree has local storage of its own in %s: %v", private, err)
	}
}

func TestPushedIsFalseOnBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	git(t, dir, "remote", "add", "origin", t.TempDir())
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	id, err := r.Create("Task", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if pushed, err := r.Pushed(id); err != nil || pushed {
		t.Errorf("Pushed = %v, %v; want false", pushed, err)
	}
}

func expectOpenError(t *testing.T, dir string, want error) error {
	t.Helper()
	r, err := gitbug.Open(dir)
	if err == nil {
		_ = r.Close()
	}
	if !errors.Is(err, want) {
		t.Fatalf("Open = %v, want %v", err, want)
	}
	return err
}

func TestOpenRefusesPartialClone(t *testing.T) {
	t.Parallel()

	t.Run("partialClone", func(t *testing.T) {
		dir := testrepo.New(t)
		git(t, dir, "config", "extensions.partialClone", "origin")
		expectOpenError(t, dir, gitbug.ErrPartialClone)
	})
	t.Run("promisor", func(t *testing.T) {
		dir := testrepo.New(t)
		git(t, dir, "config", "remote.origin.promisor", "true")
		expectOpenError(t, dir, gitbug.ErrPartialClone)
	})
}

func TestOpenRefusesImplicitPartialClone(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	f, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("[extensions]\n\tpartialClone\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	expectOpenError(t, dir, gitbug.ErrPartialClone)
}

// initWith runs git init with extra flags in a fresh directory, skipping the
// test when this git does not know them.
func initWith(t *testing.T, flags ...string) string {
	t.Helper()
	testrepo.New(t) // isolates the environment from the developer's config
	dir := t.TempDir()
	cmd := exec.Command("git", append([]string{"init", "--quiet"}, flags...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("git init %v: %v\n%s", flags, err, out)
	}
	return dir
}

func TestOpenRefusesReftable(t *testing.T) {
	t.Parallel()

	v := gitOut(t, t.TempDir(), "version")
	m := regexp.MustCompile(`(\d+)\.(\d+)`).FindStringSubmatch(v)
	if m == nil {
		t.Skipf("cannot read the git version from %q", v)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major < 2 || major == 2 && minor < 45 {
		t.Skipf("%s has no reftable", v)
	}
	dir := initWith(t, "--ref-format=reftable")
	expectOpenError(t, dir, gitbug.ErrReftable)
}

func TestOpenRefusesSHA256(t *testing.T) {
	t.Parallel()

	dir := initWith(t, "--object-format=sha256")
	expectOpenError(t, dir, gitbug.ErrSHA256)
}

// refs/tasker/data naming an object the repository does not hold fails Open,
// and the error names the ref.
func TestOpenFailsOnABoardRefToAMissingObject(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	create(t, dir, "x")
	ref := filepath.Join(gitOut(t, dir, "rev-parse", "--absolute-git-dir"), "refs", "tasker", "data")
	git(t, dir, "pack-refs", "--all", "--prune")
	if err := os.MkdirAll(filepath.Dir(ref), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ref, []byte(strings.Repeat("1", 40)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := gitbug.Open(dir)
	if err == nil {
		_ = r.Close()
		t.Fatal("Open succeeded on a board ref to a missing object")
	}
	if !strings.Contains(err.Error(), "refs/tasker/data") {
		t.Errorf("Open = %v, want it to name refs/tasker/data", err)
	}
}

// tasker.storage no longer chooses anything: whatever it says, set to the
// old storage's value or valueless, Open opens the board.
func TestOpenIgnoresTaskerStorage(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		setup func(t *testing.T, dir string)
	}{
		{"old", func(t *testing.T, dir string) { git(t, dir, "config", "tasker.storage", "old") }},
		{"valueless", func(t *testing.T, dir string) {
			f, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := f.WriteString("[tasker]\n\tstorage\n"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := testrepo.New(t)
			tt.setup(t, dir)
			id := create(t, dir, "On the board")
			if !refExists(t, dir, "refs/tasker/data") {
				t.Error("refs/tasker/data is missing")
			}
			if refExists(t, dir, "refs/bugs/"+id) {
				t.Errorf("refs/bugs/%s was written", id)
			}
		})
	}
}

// git-bug's tickets beside the board are git-bug's data: Open reads the board
// alone, and once the board exists there is nothing to hint at.
func TestOpenAcceptsRefsBugsBesideTheBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "In git-bug", "")
	id := create(t, dir, "On the board")

	r := openRepo(t, dir)
	defer closeRepo(t, r)
	if n := r.UnimportedTickets(); n != 0 {
		t.Errorf("UnimportedTickets = %d, want 0 beside a board", n)
	}
	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 || snaps[0].ID != id {
		t.Errorf("snapshots = %+v, want only the board task %s", snaps, id)
	}
}

// Before the board exists, UnimportedTickets counts the local git-bug tickets:
// refs/bugs/<id> only, not a branch that happens to live under refs/bugs/ nor
// a remote's tracking ref.
func TestUnimportedTicketsBeforeTheBoardExists(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := gitbugtest.Ticket(t, dir, "One", "")
	gitbugtest.Ticket(t, dir, "Two", "")
	git(t, dir, "update-ref", "refs/bugs/fix-login", "refs/bugs/"+a)
	git(t, dir, "update-ref", "refs/remotes/origin/bugs/"+strings.Repeat("ab", 32), "refs/bugs/"+a)

	r := openRepo(t, dir)
	defer closeRepo(t, r)
	if n := r.UnimportedTickets(); n != 2 {
		t.Errorf("UnimportedTickets = %d, want 2", n)
	}
	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 0 {
		t.Errorf("snapshots = %+v, want none before the board exists", snaps)
	}
}
