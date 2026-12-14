package gitbug

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	gbidentity "github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/task"
)

// upgradeRepo is an old-storage repository with three tasks: the first with
// labels and a comment, the third a child of the first.
func upgradeRepo(t *testing.T) (dir string, ids []string) {
	t.Helper()
	dir = newOldRepo(t)
	withRepo(t, dir, func(r *Repo) {
		for _, title := range []string{"One", "Two", "Three"} {
			id, err := r.Create(title, "body of "+title, nil)
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		if err := r.SetLabels(ids[0], []string{"t:status:wip", "t:cat:features"}, nil); err != nil {
			t.Fatal(err)
		}
		if err := r.SetLabels(ids[2], []string{"t:parent:" + ids[0]}, nil); err != nil {
			t.Fatal(err)
		}
		comment(t, r, ids[0], "a note")
	})
	return dir, ids
}

// snapshotsOf reads every task of dir through Open.
func snapshotsOf(t *testing.T, dir string) ([]task.Snapshot, []task.Unreadable) {
	t.Helper()
	var snaps []task.Snapshot
	var unreadable []task.Unreadable
	withRepo(t, dir, func(r *Repo) {
		var err error
		if snaps, unreadable, err = r.Snapshots(); err != nil {
			t.Fatal(err)
		}
	})
	return snaps, unreadable
}

// localStorage is tasker.storage in dir's own config, "" when unset.
func localStorage(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "config", "--local", "--get", "tasker.storage")
	cmd.Dir = dir
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return ""
	}
	if err != nil {
		t.Fatalf("git config --local --get tasker.storage: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// backups lists the backup bundles in dir's git directory.
func backups(t *testing.T, dir string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, ".git", "tasker", "backup-*.bundle"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func upgrade(t *testing.T, dir string) UpgradeResult {
	t.Helper()
	res, err := Upgrade(dir)
	if err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	return res
}

func TestUpgradeConvertsTheOldStorage(t *testing.T) {
	dir, _ := upgradeRepo(t)
	wantSnaps, wantUnreadable := snapshotsOf(t, dir)

	res := upgrade(t, dir)
	if res.State != Upgraded || res.Tasks != 3 || res.Identities != 1 || len(res.Remotes) != 0 {
		t.Errorf("result %+v, want Upgraded with 3 tasks, 1 identity and no remotes", res)
	}

	refs := runGit(t, dir, "for-each-ref", "--format=%(refname)")
	if !slices.Contains(strings.Split(refs, "\n"), boardRefName) {
		t.Errorf("no %s in\n%s", boardRefName, refs)
	}
	for _, prefix := range []string{"refs/bugs/", "refs/identities/", "refs/tasker/upgrade"} {
		if strings.Contains(refs, prefix) {
			t.Errorf("%s still present in\n%s", prefix, refs)
		}
	}
	if got := localStorage(t, dir); got != "board" {
		t.Errorf("tasker.storage = %q, want board", got)
	}
	if res.Backup == "" || filepath.Dir(res.Backup) != filepath.Join(dir, ".git", "tasker") {
		t.Errorf("backup at %q, want it in <gitdir>/tasker", res.Backup)
	}
	heads := runGit(t, dir, "bundle", "list-heads", res.Backup)
	if n := len(strings.Split(heads, "\n")); n != 4 {
		t.Errorf("the backup lists %d refs, want 4:\n%s", n, heads)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", upgradeCacheNamespace)); !os.IsNotExist(err) {
		t.Errorf("the staged board's cache is still there: %v", err)
	}

	gotSnaps, gotUnreadable := snapshotsOf(t, dir)
	if !reflect.DeepEqual(gotSnaps, wantSnaps) || !reflect.DeepEqual(gotUnreadable, wantUnreadable) {
		t.Errorf("after the upgrade\n%+v %+v\nwant\n%+v %+v", gotSnaps, gotUnreadable, wantSnaps, wantUnreadable)
	}
}

func TestUpgradeNothingToUpgrade(t *testing.T) {
	dir := newOldRepo(t)
	if res := upgrade(t, dir); res.State != NothingToUpgrade {
		t.Errorf("state %v, want NothingToUpgrade", res.State)
	}
	if b := backups(t, dir); len(b) > 0 {
		t.Errorf("backups written: %v", b)
	}
	if got := localStorage(t, dir); got != "" {
		t.Errorf("tasker.storage = %q, want it unset", got)
	}
}

// addOutdatedRef points a ref in git-bug's outdated 40-hex id format at an
// empty commit and returns its name.
func addOutdatedRef(t *testing.T, dir string) string {
	t.Helper()
	tree := runGitIn(t, dir, "", "mktree")
	commit := runGit(t, dir, "commit-tree", tree, "-m", "x")
	ref := "refs/bugs/" + strings.Repeat("d", 40)
	runGit(t, dir, "update-ref", ref, commit)
	return ref
}

func TestUpgradeNothingToUpgradeNamesOutdatedRefs(t *testing.T) {
	dir := newOldRepo(t)
	ref := addOutdatedRef(t, dir)
	res := upgrade(t, dir)
	if res.State != NothingToUpgrade {
		t.Fatalf("state %v, want NothingToUpgrade", res.State)
	}
	if !reflect.DeepEqual(res.Outdated, []string{ref}) {
		t.Errorf("outdated %v, want [%s]", res.Outdated, ref)
	}
}

func TestUpgradeAlreadyOnBoardNamesOutdatedRefs(t *testing.T) {
	dir, _ := upgradeRepo(t)
	upgrade(t, dir)
	ref := addOutdatedRef(t, dir)
	res := upgrade(t, dir)
	if res.State != AlreadyOnBoard {
		t.Fatalf("state %v, want AlreadyOnBoard", res.State)
	}
	if !reflect.DeepEqual(res.Outdated, []string{ref}) {
		t.Errorf("outdated %v, want [%s]", res.Outdated, ref)
	}
}

func TestUpgradeTwiceIsNoop(t *testing.T) {
	dir, _ := upgradeRepo(t)
	upgrade(t, dir)
	board := runGit(t, dir, "rev-parse", boardRefName)

	if res := upgrade(t, dir); res.State != AlreadyOnBoard {
		t.Errorf("second run: state %v, want AlreadyOnBoard", res.State)
	}
	if got := runGit(t, dir, "rev-parse", boardRefName); got != board {
		t.Errorf("%s moved from %s to %s", boardRefName, board, got)
	}
	if b := backups(t, dir); len(b) != 1 {
		t.Errorf("backups %v, want the first run's only", b)
	}
}

func TestUpgradeAlreadyOnBoardSetsConfig(t *testing.T) {
	dir := newOldRepo(t)
	runGit(t, dir, "config", "tasker.storage", "board")
	createTask(t, dir, "On the board")
	runGit(t, dir, "config", "--unset", "tasker.storage")

	if res := upgrade(t, dir); res.State != AlreadyOnBoard {
		t.Errorf("state %v, want AlreadyOnBoard", res.State)
	}
	if got := localStorage(t, dir); got != "board" {
		t.Errorf("tasker.storage = %q, want board", got)
	}
}

func TestUpgradeRefusesBoardBesideOldRefs(t *testing.T) {
	dir := newOldRepo(t)
	runGit(t, dir, "config", "tasker.storage", "board")
	createTask(t, dir, "On the board")
	stray := "refs/bugs/" + strings.Repeat("a", 64)
	runGit(t, dir, "update-ref", stray, boardRefName)
	before := runGit(t, dir, "for-each-ref")

	_, err := Upgrade(dir)
	if !errors.Is(err, ErrBoardBesideOldRefs) {
		t.Fatalf("Upgrade: %v, want ErrBoardBesideOldRefs", err)
	}
	if !strings.Contains(err.Error(), stray) {
		t.Errorf("%q does not name %s", err, stray)
	}
	if after := runGit(t, dir, "for-each-ref"); after != before {
		t.Errorf("refs changed:\n%s\nwant\n%s", after, before)
	}
	if b := backups(t, dir); len(b) > 0 {
		t.Errorf("backups written: %v", b)
	}
}

func TestUpgradeWithGlobalBoardSetting(t *testing.T) {
	dir, _ := upgradeRepo(t)
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[tasker]\n\tstorage = board\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)

	if res := upgrade(t, dir); res.State != Upgraded || res.Tasks != 3 {
		t.Errorf("result %+v, want Upgraded with 3 tasks", res)
	}
	if got := localStorage(t, dir); got != "board" {
		t.Errorf("tasker.storage = %q, want board in the local config too", got)
	}
}

func TestUpgradeMergesAndConvertsTracking(t *testing.T) {
	a, ids := upgradeRepo(t)
	b := newOldRepo(t)
	runGit(t, b, "remote", "add", "origin", a)
	runGit(t, b, "fetch", "--quiet", "origin", "refs/bugs/*:refs/bugs/*", "refs/identities/*:refs/identities/*")
	withRepo(t, a, func(r *Repo) {
		if err := r.SetTitle(ids[1], "Two, edited in A"); err != nil {
			t.Fatal(err)
		}
	})
	runGit(t, b, "fetch", "--quiet", "origin",
		"refs/bugs/*:refs/remotes/origin/bugs/*", "refs/identities/*:refs/remotes/origin/identities/*")
	onlyB := createTask(t, b, "Only in B")

	res := upgrade(t, b)
	if res.State != Upgraded || res.Tasks != 4 || !slices.Equal(res.Remotes, []string{"origin"}) {
		t.Errorf("result %+v, want Upgraded with 4 tasks and remote origin", res)
	}
	if !refExistsIn(t, b, "refs/tasker/remotes/origin/data") {
		t.Fatal("no tracking board for origin")
	}
	if refs := runGit(t, b, "for-each-ref", "refs/remotes"); refs != "" {
		t.Errorf("old tracking refs left:\n%s", refs)
	}
	withRepo(t, b, func(r *Repo) {
		snaps, _, err := r.Snapshots()
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(snaps, func(s task.Snapshot) bool { return s.ID == ids[1] })
		if i < 0 || snaps[i].Title != "Two, edited in A" {
			t.Errorf("task %s on B's board: %+v, want A's edit", ids[1], snaps)
		}
		for _, id := range ids {
			if pushed, err := r.Pushed(id); err != nil || !pushed {
				t.Errorf("Pushed(%s) = %v, %v; want true", id, pushed, err)
			}
		}
		if pushed, err := r.Pushed(onlyB); err != nil || pushed {
			t.Errorf("Pushed(%s) = %v, %v; want false", onlyB, pushed, err)
		}
	})
}

func refExistsIn(t *testing.T, dir, ref string) bool {
	t.Helper()
	cmd := exec.Command("git", "show-ref", "--verify", "--quiet", ref)
	cmd.Dir = dir
	return cmd.Run() == nil
}

// signedOnTop stores a commit signed with a stand-in PGP signature, with
// head's tree and head as its parent, and returns its hash.
func signedOnTop(t *testing.T, dir, head string) string {
	t.Helper()
	return signedCommit(t, dir, head, pgpSig)
}

// damageOld makes old-storage task id unreadable: a commit whose tree holds
// junk becomes its head.
func damageOld(t *testing.T, dir, id string) {
	t.Helper()
	junk := runGitIn(t, dir, "junk\n", "hash-object", "-w", "--stdin")
	tree := runGitIn(t, dir, "100644 blob "+junk+"\tjunk\n", "mktree")
	head := runGit(t, dir, "rev-parse", "refs/bugs/"+id)
	commit := runGit(t, dir, "commit-tree", tree, "-p", head, "-m", "test: damage")
	runGit(t, dir, "update-ref", "refs/bugs/"+id, commit, head)
}

func runGitIn(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// expectSignedAbort checks an upgrade refused for signed history and left
// nothing but the backup.
func expectSignedAbort(t *testing.T, dir string, id string) {
	t.Helper()
	before := runGit(t, dir, "for-each-ref")
	_, err := Upgrade(dir)
	var signed *SignedError
	if !errors.Is(err, ErrSignedHistory) || !errors.As(err, &signed) || !slices.Contains(signed.IDs, "bugs/"+id) {
		t.Fatalf("Upgrade: %v, want a SignedError naming %s", err, id)
	}
	if out := runGit(t, dir, "for-each-ref", "refs/tasker"); out != "" {
		t.Errorf("refs written under refs/tasker:\n%s", out)
	}
	if after := runGit(t, dir, "for-each-ref"); after != before {
		t.Errorf("refs changed:\n%s\nwant\n%s", after, before)
	}
	if got := localStorage(t, dir); got != "" {
		t.Errorf("tasker.storage = %q, want it unset", got)
	}
	if b := backups(t, dir); len(b) != 1 {
		t.Errorf("backups %v, want one", b)
	}
}

func TestUpgradeAbortsOnSignedHistory(t *testing.T) {
	dir := newOldRepo(t)
	id := createTask(t, dir, "Signed")
	head := runGit(t, dir, "rev-parse", "refs/bugs/"+id)
	runGit(t, dir, "update-ref", "refs/bugs/"+id, signedOnTop(t, dir, head), head)

	expectSignedAbort(t, dir, id)
}

// The signed commit is reachable from a tracking ref alone: the local copy is
// damaged, so it is not merged, and only the tracking board's conversion
// walks the signed commit.
func TestUpgradeAbortsOnSignedTrackingOnlyCommit(t *testing.T) {
	dir := newOldRepo(t)
	id := createTask(t, dir, "Signed on the remote")
	head := runGit(t, dir, "rev-parse", "refs/bugs/"+id)
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+id, signedOnTop(t, dir, head))
	damageOld(t, dir, id)

	expectSignedAbort(t, dir, id)
}

// stopAt runs f as the seam at step, the others doing nothing.
func stopAt(t *testing.T, step string, f func() error) {
	t.Helper()
	t.Cleanup(SetUpgradeStepForTest(func(s string) error {
		if s == step {
			return f()
		}
		return nil
	}))
}

// refValues is every ref of dir with its commit, one per line.
func refValues(t *testing.T, dir string, patterns ...string) string {
	t.Helper()
	return runGit(t, dir, append([]string{"for-each-ref", "--format=%(refname) %(objectname)"}, patterns...)...)
}

func TestUpgradeStopsWhenAnOldRefMovesBeforeTheDelete(t *testing.T) {
	dir, ids := upgradeRepo(t)
	var want string
	stopAt(t, "switch", func() error {
		head := runGit(t, dir, "rev-parse", "refs/bugs/"+ids[1])
		moved := runGit(t, dir, "commit-tree", head+"^{tree}", "-p", head, "-m", "test: an old binary's write")
		runGit(t, dir, "update-ref", "refs/bugs/"+ids[1], moved, head)
		want = refValues(t, dir, "refs/bugs", "refs/identities")
		return nil
	})

	res, err := Upgrade(dir)
	if err == nil {
		t.Fatal("Upgrade succeeded with an old ref moved under it")
	}
	if got := refValues(t, dir, "refs/bugs", "refs/identities"); got != want || len(strings.Split(got, "\n")) != 4 {
		t.Errorf("old refs\n%s\nwant\n%s", got, want)
	}
	if res.Backup == "" {
		t.Error("the result does not name the backup")
	}
	if len(backups(t, dir)) != 1 {
		t.Errorf("backups %v, want one", backups(t, dir))
	}
}

func TestUpgradeStopsWhenAnOldRefAppearsBeforeTheDelete(t *testing.T) {
	dir, ids := upgradeRepo(t)
	created := "refs/bugs/" + strings.Repeat("b", 64)
	var value string
	stopAt(t, "switch", func() error {
		value = runGit(t, dir, "rev-parse", "refs/bugs/"+ids[0])
		runGit(t, dir, "update-ref", created, value)
		return nil
	})

	res, err := Upgrade(dir)
	if !errors.Is(err, ErrOldStorageChanged) || !strings.Contains(err.Error(), created) {
		t.Fatalf("Upgrade: %v, want ErrOldStorageChanged naming %s", err, created)
	}
	if !refExistsIn(t, dir, "refs/tasker/upgrade") {
		t.Error("the staging ref is gone, so a rerun cannot resume")
	}
	if got := runGit(t, dir, "rev-parse", created); got != value {
		t.Errorf("%s = %s, want %s", created, got, value)
	}
	if res.Backup == "" {
		t.Error("the result does not name the backup")
	}
}

func TestUpgradeParityFailureChangesNothing(t *testing.T) {
	dir, _ := upgradeRepo(t)
	stopAt(t, "convert", func() error {
		empty := runGitIn(t, dir, "", "mktree")
		broken := runGit(t, dir, "commit-tree", empty, "-m", "test: a broken conversion")
		runGit(t, dir, "update-ref", "refs/tasker/upgrade", broken)
		return nil
	})
	before := refValues(t, dir, "refs/bugs", "refs/identities")

	_, err := Upgrade(dir)
	if !errors.Is(err, ErrParity) {
		t.Fatalf("Upgrade: %v, want ErrParity", err)
	}
	if got := refValues(t, dir, "refs/bugs", "refs/identities"); got != before {
		t.Errorf("old refs\n%s\nwant\n%s", got, before)
	}
	if refExistsIn(t, dir, boardRefName) {
		t.Errorf("%s written", boardRefName)
	}
	if got := localStorage(t, dir); got != "" {
		t.Errorf("tasker.storage = %q, want it unset", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", upgradeCacheNamespace)); !os.IsNotExist(err) {
		t.Errorf("the staged board's cache is still there: %v", err)
	}
}

func TestBackupNeverReplacesAFile(t *testing.T) {
	folder := t.TempDir()
	taken := filepath.Join(folder, "backup-20261209-120000.bundle")
	if err := os.WriteFile(taken, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"backup-20261209-120000-2.bundle", "backup-20261209-120000-3.bundle"} {
		got, err := reserveBackup(folder, "20261209-120000")
		if err != nil {
			t.Fatal(err)
		}
		if got != filepath.Join(folder, want) {
			t.Errorf("reserved %s, want %s", got, want)
		}
	}
	if b, _ := os.ReadFile(taken); string(b) != "keep" {
		t.Errorf("the existing backup holds %q", b)
	}
}

func TestUpgradeDropsStaleTrackingBoards(t *testing.T) {
	dir, _ := upgradeRepo(t)
	runGit(t, dir, "update-ref", "refs/tasker/remotes/gone/data", "refs/bugs/"+strings.Split(runGit(t, dir, "for-each-ref", "--format=%(refname:lstrip=2)", "refs/bugs"), "\n")[0])

	upgrade(t, dir)
	if refExistsIn(t, dir, "refs/tasker/remotes/gone/data") {
		t.Error("the stale tracking board of gone is still there")
	}
}

// An identity the old storage cannot read is not merged, as for tasks: its
// tracking ref is converted as it is.
func TestUpgradeSkipsAnUnreadableLocalIdentity(t *testing.T) {
	dir, _ := upgradeRepo(t)
	id := runGit(t, dir, "for-each-ref", "--format=%(refname:lstrip=2)", "refs/identities")
	head := runGit(t, dir, "rev-parse", "refs/identities/"+id)
	runGit(t, dir, "update-ref", "refs/remotes/origin/identities/"+id, head)
	junk := runGitIn(t, dir, "junk\n", "hash-object", "-w", "--stdin")
	tree := runGitIn(t, dir, "100644 blob "+junk+"\tjunk\n", "mktree")
	commit := runGit(t, dir, "commit-tree", tree, "-p", head, "-m", "test: damage")
	runGit(t, dir, "update-ref", "refs/identities/"+id, commit, head)
	// The user identity is not the one damaged: git-bug cannot merge at all
	// without reading that one.
	runGit(t, dir, "config", "--unset", "git-bug.identity")
	testrepoDropOldCache(t, dir)

	res, err := Upgrade(dir)
	if err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	if res.State != Upgraded || !slices.Equal(res.Remotes, []string{"origin"}) {
		t.Errorf("result %+v, want Upgraded with remote origin", res)
	}
}

func testrepoDropOldCache(t *testing.T, dir string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(dir, ".git", oldNamespace)); err != nil {
		t.Fatal(err)
	}
}

// withOldStorage opens dir's old storage directly, whatever tasker.storage
// says, as an old binary still running would.
func withOldStorage(t *testing.T, dir string, f func(r *Repo)) {
	t.Helper()
	gitDir := filepath.Join(dir, ".git")
	repo, err := repository.OpenDefault(gitDir, oldNamespace)
	if err != nil {
		t.Fatal(err)
	}
	r, err := openCache(repo, gitDir, func(string) repository.ChangeSource { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	f(r)
}

// expectUpgraded checks dir is on the board with nothing of the upgrade
// left, and holds wantSnaps.
func expectUpgraded(t *testing.T, dir string, wantSnaps []task.Snapshot, wantUnreadable []task.Unreadable) {
	t.Helper()
	refs := runGit(t, dir, "for-each-ref", "--format=%(refname)")
	if !slices.Contains(strings.Split(refs, "\n"), boardRefName) {
		t.Errorf("no %s in\n%s", boardRefName, refs)
	}
	for _, prefix := range []string{"refs/bugs/", "refs/identities/", "refs/tasker/upgrade"} {
		if strings.Contains(refs, prefix) {
			t.Errorf("%s still present in\n%s", prefix, refs)
		}
	}
	if got := localStorage(t, dir); got != "board" {
		t.Errorf("tasker.storage = %q, want board", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", upgradeCacheNamespace)); !os.IsNotExist(err) {
		t.Errorf("the staged board's cache is still there: %v", err)
	}
	gotSnaps, gotUnreadable := snapshotsOf(t, dir)
	if !reflect.DeepEqual(gotSnaps, wantSnaps) || !reflect.DeepEqual(gotUnreadable, wantUnreadable) {
		t.Errorf("after the upgrade\n%+v %+v\nwant\n%+v %+v", gotSnaps, gotUnreadable, wantSnaps, wantUnreadable)
	}
}

var errInterrupt = errors.New("test: interrupted")

func TestUpgradeResumesAfterEachStep(t *testing.T) {
	for _, step := range []string{"backup", "merge", "convert", "parity", "config", "switch", "delete"} {
		t.Run(step, func(t *testing.T) {
			dir, _ := upgradeRepo(t)
			wantSnaps, wantUnreadable := snapshotsOf(t, dir)

			restore := SetUpgradeStepForTest(func(s string) error {
				if s == step {
					return errInterrupt
				}
				return nil
			})
			_, err := Upgrade(dir)
			restore()
			if !errors.Is(err, errInterrupt) {
				t.Fatalf("Upgrade stopped at %s: %v, want the interrupt", step, err)
			}

			want := Upgraded
			if step == "delete" {
				want = Finished
			}
			bundles := len(backups(t, dir))
			res := upgrade(t, dir)
			if res.State != want {
				t.Errorf("rerun: state %v, want %v", res.State, want)
			}
			// From the switch on, the rerun resumes or finishes: no new
			// backup. Before it, refs/tasker/data is absent: it backs up again.
			if step == "switch" || step == "delete" {
				if res.Backup != "" || len(backups(t, dir)) != bundles {
					t.Errorf("rerun backup %q, bundles %v; want none new", res.Backup, backups(t, dir))
				}
			} else if res.Backup == "" || len(backups(t, dir)) != bundles+1 {
				t.Errorf("rerun backup %q, bundles %v; want one new", res.Backup, backups(t, dir))
			}
			if res.BackupDir != filepath.Join(dir, ".git", "tasker") {
				t.Errorf("rerun backup folder %q", res.BackupDir)
			}
			expectUpgraded(t, dir, wantSnaps, wantUnreadable)
		})
	}
}

func TestCommandsRefusedMidUpgrade(t *testing.T) {
	for step, want := range map[string]string{
		"config": "Run tasker upgrade to move them onto the board.",
		"switch": "Run tasker upgrade to finish the upgrade.",
	} {
		t.Run(step, func(t *testing.T) {
			dir, _ := upgradeRepo(t)
			stopAt(t, step, func() error { return errInterrupt })
			if _, err := Upgrade(dir); !errors.Is(err, errInterrupt) {
				t.Fatalf("Upgrade: %v, want the interrupt", err)
			}

			r, err := Open(dir)
			if err == nil {
				_ = r.Close()
			}
			if !errors.Is(err, ErrOldRefsOnBoard) {
				t.Fatalf("Open = %v, want ErrOldRefsOnBoard", err)
			}
			if !strings.HasSuffix(err.Error(), want) {
				t.Errorf("the refusal does not end with %q:\n%s", want, err)
			}
		})
	}
}

func TestUpgradeRerunAfterOldStorageChanged(t *testing.T) {
	dir, ids := upgradeRepo(t)
	stopAt(t, "switch", func() error {
		withOldStorage(t, dir, func(r *Repo) {
			if err := r.SetLabels(ids[1], []string{"t:cat:late"}, nil); err != nil {
				t.Fatal(err)
			}
		})
		return nil
	})

	res, err := Upgrade(dir)
	if !errors.Is(err, ErrOldStorageChanged) {
		t.Fatalf("Upgrade: %v, want ErrOldStorageChanged", err)
	}
	if res.Backup == "" {
		t.Error("the result does not name the backup")
	}
	before := refValues(t, dir, "refs/bugs", "refs/identities")
	if n := len(strings.Split(before, "\n")); n != 4 {
		t.Errorf("old refs after the failed delete:\n%s\nwant all 4", before)
	}

	t.Cleanup(SetUpgradeStepForTest(func(string) error { return nil }))
	bundles := len(backups(t, dir))
	if res := upgrade(t, dir); res.State != Upgraded || res.Backup != "" {
		t.Errorf("rerun: %+v, want Upgraded with no new backup", res)
	}
	if n := len(backups(t, dir)); n != bundles {
		t.Errorf("%d backups after the rerun, want %d", n, bundles)
	}
	snaps, _ := snapshotsOf(t, dir)
	i := slices.IndexFunc(snaps, func(s task.Snapshot) bool { return s.ID == ids[1] })
	if i < 0 || !slices.Contains(snaps[i].Labels, "t:cat:late") {
		t.Errorf("task %s on the board: %+v, want the label written mid-upgrade", ids[1], snaps)
	}
}

// An old ref created after the snapshot survives the delete, which took the
// others; the staging ref is kept. The rerun resumes from it: it converts the
// late ref and carries the board's other entities over.
func TestUpgradeResumesAfterAnOldRefAppears(t *testing.T) {
	dir, ids := upgradeRepo(t)
	var late string
	stopAt(t, "switch", func() error {
		withOldStorage(t, dir, func(r *Repo) {
			var err error
			if late, err = r.Create("Late", "", nil); err != nil {
				t.Fatal(err)
			}
		})
		return nil
	})
	if _, err := Upgrade(dir); !errors.Is(err, ErrOldStorageChanged) {
		t.Fatalf("Upgrade: %v, want ErrOldStorageChanged", err)
	}
	if data, staging := runGit(t, dir, "rev-parse", boardRefName), runGit(t, dir, "rev-parse", "refs/tasker/upgrade"); data != staging {
		t.Fatalf("%s at %s, staging at %s; want them equal", boardRefName, data, staging)
	}
	if left := runGit(t, dir, "for-each-ref", "--format=%(refname)", "refs/bugs", "refs/identities"); left != "refs/bugs/"+late {
		t.Fatalf("old refs left:\n%s\nwant the late one only", left)
	}

	t.Cleanup(SetUpgradeStepForTest(func(string) error { return nil }))
	if res := upgrade(t, dir); res.State != Upgraded || res.Tasks != 4 {
		t.Errorf("rerun: %+v, want Upgraded with all 4 tasks", res)
	}
	snaps, _ := snapshotsOf(t, dir)
	for _, id := range append(ids, late) {
		if !slices.ContainsFunc(snaps, func(s task.Snapshot) bool { return s.ID == id }) {
			t.Errorf("task %s is not on the board: %+v", id, snaps)
		}
	}
	if refExistsIn(t, dir, "refs/tasker/upgrade") {
		t.Error("the staging ref is still there")
	}
}

// Killed after the switch, with the old refs then deleted and a late one
// created (as a run killed inside the delete would leave it, an old binary
// writing meanwhile): the rerun keeps every entity the board had, local and
// tracking, and adds the late task.
func TestUpgradeResumeCarriesTheBoardsEntities(t *testing.T) {
	dir, ids := upgradeRepo(t)
	runGit(t, dir, "remote", "add", "origin", t.TempDir())
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+ids[0], "refs/bugs/"+ids[0])
	stopAt(t, "switch", func() error { return errInterrupt })
	if _, err := Upgrade(dir); !errors.Is(err, errInterrupt) {
		t.Fatalf("Upgrade: %v, want the interrupt", err)
	}
	var late string
	var wantSnaps []task.Snapshot
	var wantUnreadable []task.Unreadable
	withOldStorage(t, dir, func(r *Repo) {
		var err error
		if late, err = r.Create("Late", "", nil); err != nil {
			t.Fatal(err)
		}
		if wantSnaps, wantUnreadable, err = r.Snapshots(); err != nil {
			t.Fatal(err)
		}
	})
	for _, ref := range strings.Split(runGit(t, dir, "for-each-ref", "--format=%(refname)", "refs/bugs", "refs/identities", "refs/remotes"), "\n") {
		if ref != "refs/bugs/"+late {
			runGit(t, dir, "update-ref", "-d", ref)
		}
	}

	t.Cleanup(SetUpgradeStepForTest(func(string) error { return nil }))
	res := upgrade(t, dir)
	if res.State != Upgraded || res.Tasks != 4 || res.Identities != 1 || !slices.Equal(res.Remotes, []string{"origin"}) {
		t.Errorf("rerun: %+v, want Upgraded with 4 tasks, 1 identity and remote origin", res)
	}
	expectUpgraded(t, dir, wantSnaps, wantUnreadable)
	withRepo(t, dir, func(r *Repo) {
		if pushed, err := r.Pushed(ids[0]); err != nil || !pushed {
			t.Errorf("Pushed(%s) = %v, %v; want the tracking board carried over", ids[0], pushed, err)
		}
	})
}

// Old refs beside a board with no staging ref are refused, not resumed.
func TestUpgradeRefusesOldRefsBesideAFinishedBoard(t *testing.T) {
	dir, ids := upgradeRepo(t)
	upgrade(t, dir)
	runGit(t, dir, "update-ref", "refs/bugs/"+ids[0], runGit(t, dir, "rev-parse", boardRefName))

	if _, err := Upgrade(dir); !errors.Is(err, ErrBoardBesideOldRefs) {
		t.Fatalf("Upgrade: %v, want ErrBoardBesideOldRefs", err)
	}
}

// With the old refs gone but the staging ref left, a rerun finishes: it
// points refs/tasker/data at the staging commit if it is absent.
func TestUpgradeFinishesWithoutTheBoardRef(t *testing.T) {
	dir, _ := upgradeRepo(t)
	wantSnaps, wantUnreadable := snapshotsOf(t, dir)
	stopAt(t, "delete", func() error { return errInterrupt })
	if _, err := Upgrade(dir); !errors.Is(err, errInterrupt) {
		t.Fatalf("Upgrade: %v, want the interrupt", err)
	}
	runGit(t, dir, "update-ref", "-d", boardRefName)

	t.Cleanup(SetUpgradeStepForTest(func(string) error { return nil }))
	if res := upgrade(t, dir); res.State != Finished {
		t.Errorf("rerun: state %v, want Finished", res.State)
	}
	expectUpgraded(t, dir, wantSnaps, wantUnreadable)
}

// lateRefState leaves dir as a run does that met an old ref created after its
// snapshot: the late task's ref alone, beside refs/tasker/data and the staging
// ref at the same commit. It returns the earlier tasks and the late one.
func lateRefState(t *testing.T) (dir string, ids []string, late string) {
	t.Helper()
	dir, ids = upgradeRepo(t)
	restore := SetUpgradeStepForTest(func(s string) error {
		if s == "switch" {
			withOldStorage(t, dir, func(r *Repo) {
				var err error
				if late, err = r.Create("Late", "", nil); err != nil {
					t.Fatal(err)
				}
			})
		}
		return nil
	})
	defer restore()
	if _, err := Upgrade(dir); !errors.Is(err, ErrOldStorageChanged) {
		t.Fatalf("Upgrade: %v, want ErrOldStorageChanged", err)
	}
	return dir, ids, late
}

// A resume that stops again, before its switch or at a failed parity check,
// stays resumable: the next run neither refuses nor loses a task.
func TestUpgradeResumeStoppedAgainStaysResumable(t *testing.T) {
	for name, seam := range map[string]func(dir string) error{
		"convert": func(string) error { return errInterrupt },
		"parity failure": func(dir string) error {
			// A broken conversion, built on the board as a resume's is.
			empty := runGitIn(t, dir, "", "mktree")
			broken := runGit(t, dir, "commit-tree", empty, "-p", boardRefName, "-m", "test: a broken conversion")
			runGit(t, dir, "update-ref", "refs/tasker/upgrade", broken)
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir, ids, late := lateRefState(t)
			restore := SetUpgradeStepForTest(func(s string) error {
				if s == "convert" {
					return seam(dir)
				}
				return nil
			})
			_, err := Upgrade(dir)
			restore()
			if err == nil {
				t.Fatal("the resume did not stop")
			}
			if runGit(t, dir, "rev-parse", boardRefName) == runGit(t, dir, "rev-parse", "refs/tasker/upgrade") {
				t.Fatal("the staging ref was not replaced, so the test checks nothing")
			}
			oerr := expectOpenErr(t, dir)
			if want := "Run tasker upgrade to finish the upgrade."; !strings.HasSuffix(oerr.Error(), want) {
				t.Errorf("the refusal does not end with %q:\n%s", want, oerr)
			}

			if res := upgrade(t, dir); res.State != Upgraded || res.Tasks != 4 {
				t.Errorf("rerun: %+v, want Upgraded with 4 tasks", res)
			}
			snaps, _ := snapshotsOf(t, dir)
			for _, id := range append(ids, late) {
				if !slices.ContainsFunc(snaps, func(s task.Snapshot) bool { return s.ID == id }) {
					t.Errorf("task %s is not on the board: %+v", id, snaps)
				}
			}
		})
	}
}

func expectOpenErr(t *testing.T, dir string) error {
	t.Helper()
	r, err := Open(dir)
	if err == nil {
		_ = r.Close()
		t.Fatal("Open succeeded mid-upgrade")
	}
	if !errors.Is(err, ErrOldRefsOnBoard) {
		t.Fatalf("Open = %v, want ErrOldRefsOnBoard", err)
	}
	return err
}

// A run stopped before the config leaves the old storage in use: the rerun
// starts over with a new backup, holding what was written meanwhile.
func TestUpgradeBacksUpAgainBeforeTheConfig(t *testing.T) {
	dir, _ := upgradeRepo(t)
	stopAt(t, "convert", func() error { return errInterrupt })
	if _, err := Upgrade(dir); !errors.Is(err, errInterrupt) {
		t.Fatalf("Upgrade: %v, want the interrupt", err)
	}
	added := createTask(t, dir, "Written between the runs")

	t.Cleanup(SetUpgradeStepForTest(func(string) error { return nil }))
	res := upgrade(t, dir)
	if res.State != Upgraded || res.Backup == "" {
		t.Fatalf("rerun: %+v, want Upgraded with a backup", res)
	}
	if n := len(backups(t, dir)); n != 2 {
		t.Errorf("%d backups, want 2", n)
	}
	if heads := runGit(t, dir, "bundle", "list-heads", res.Backup); !strings.Contains(heads, "refs/bugs/"+added) {
		t.Errorf("the new backup lacks refs/bugs/%s:\n%s", added, heads)
	}
}

// A branch named like an old namespace, refs/remotes/origin/bugs/fix-login,
// is not an old ref: its key is no entity id.
const branchLikeOldRef = "refs/remotes/origin/bugs/fix-login"

func TestUpgradeLeavesABranchNamedLikeAnOldRef(t *testing.T) {
	dir, ids := upgradeRepo(t)
	wantSnaps, wantUnreadable := snapshotsOf(t, dir)
	branch := runGit(t, dir, "rev-parse", "refs/bugs/"+ids[0])
	runGit(t, dir, "update-ref", branchLikeOldRef, branch)

	res := upgrade(t, dir)
	if res.State != Upgraded || res.Tasks != 3 || len(res.Remotes) != 0 {
		t.Errorf("result %+v, want Upgraded with 3 tasks and no remotes", res)
	}
	if got := runGit(t, dir, "rev-parse", branchLikeOldRef); got != branch {
		t.Errorf("%s = %s, want it untouched at %s", branchLikeOldRef, got, branch)
	}
	if heads := runGit(t, dir, "bundle", "list-heads", res.Backup); strings.Contains(heads, branchLikeOldRef) {
		t.Errorf("the backup holds %s:\n%s", branchLikeOldRef, heads)
	}
	expectUpgraded(t, dir, wantSnaps, wantUnreadable)
}

func TestOpenIgnoresABranchNamedLikeAnOldRef(t *testing.T) {
	dir := newOldRepo(t)
	runGit(t, dir, "config", "tasker.storage", "board")
	createTask(t, dir, "On the board")
	runGit(t, dir, "update-ref", branchLikeOldRef, boardRefName)

	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	_ = r.Close()
}

func TestParseOldRef(t *testing.T) {
	id := strings.Repeat("ab", 32)
	for name, want := range map[string][3]string{
		"refs/bugs/" + id:                  {"", bugsNamespace, id},
		"refs/identities/" + id:            {"", "identities", id},
		"refs/remotes/origin/bugs/" + id:   {"origin", bugsNamespace, id},
		"refs/remotes/up/identities/" + id: {"up", "identities", id},
		"refs/bugs/fix-login":              {},
		"refs/bugs/" + id[:40]:             {},
		"refs/bugs/" + strings.ToUpper(id): {},
		"refs/bugs/" + id + "/x":           {},
		branchLikeOldRef:                   {},
		"refs/remotes/origin/heads/" + id:  {},
		"refs/remotes/a/b/bugs/" + id:      {},
		"refs/remotes//bugs/" + id:         {},
		"refs/heads/" + id:                 {},
		"bugs/" + id:                       {},
	} {
		remote, ns, key, ok := parseOldRef(name)
		if ok != (want != [3]string{}) || [3]string{remote, ns, key} != want {
			t.Errorf("parseOldRef(%s) = %q, %q, %q, %v; want %q", name, remote, ns, key, ok, want)
		}
	}
}

// A tracking ref that cannot be merged into a readable local task stops the
// upgrade before the conversion: nothing but the backup is written.
func TestUpgradeMergeFailureAbortsBeforeTheConversion(t *testing.T) {
	dir, ids := upgradeRepo(t)
	junk := runGitIn(t, dir, "junk\n", "hash-object", "-w", "--stdin")
	tree := runGitIn(t, dir, "100644 blob "+junk+"\tjunk\n", "mktree")
	head := runGit(t, dir, "rev-parse", "refs/bugs/"+ids[1])
	bad := runGit(t, dir, "commit-tree", tree, "-p", head, "-m", "test: damage")
	tracking := "refs/remotes/origin/bugs/" + ids[1]
	runGit(t, dir, "update-ref", tracking, bad)

	_, err := Upgrade(dir)
	if err == nil {
		t.Fatal("Upgrade succeeded with an unmergeable tracking ref")
	}
	if !strings.Contains(err.Error(), ids[1]) {
		t.Errorf("%q does not name %s", err, ids[1])
	}
	if out := runGit(t, dir, "for-each-ref", "refs/tasker"); out != "" {
		t.Errorf("refs written under refs/tasker:\n%s", out)
	}
	for _, want := range []string{tracking, "git update-ref -d <ref>"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not name %s", err, want)
		}
	}
	if got := runGit(t, dir, "rev-parse", tracking); got != bad {
		t.Errorf("%s = %s, want %s", tracking, got, bad)
	}
	if got := localStorage(t, dir); got != "" {
		t.Errorf("tasker.storage = %q, want it unset", got)
	}
	if b := backups(t, dir); len(b) != 1 {
		t.Errorf("backups %v, want one", b)
	}
}

// A task the old storage cannot read is not merged: its tracking ref is
// converted as it is, and the board reads the task as the old storage did.
func TestUpgradeCarriesAnUnreadableTaskWithATrackingRef(t *testing.T) {
	dir, ids := upgradeRepo(t)
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+ids[1], "refs/bugs/"+ids[1])
	damageOld(t, dir, ids[1])
	testrepoDropOldCache(t, dir)
	wantSnaps, wantUnreadable := snapshotsOf(t, dir)
	if len(wantUnreadable) != 1 || wantUnreadable[0].ID != ids[1] {
		t.Fatalf("unreadable before the upgrade: %+v, want %s", wantUnreadable, ids[1])
	}

	res, err := Upgrade(dir)
	if err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	if res.State != Upgraded || !slices.Equal(res.Remotes, []string{"origin"}) {
		t.Errorf("result %+v, want Upgraded with remote origin", res)
	}
	expectUpgraded(t, dir, wantSnaps, wantUnreadable)
}

// A tasker.storage=board the user set before the upgrade does not stand for
// one an earlier run set: a run stopped before refs/tasker/data exists starts
// over with a new backup.
func TestUpgradeBacksUpAgainWithAUserSetConfig(t *testing.T) {
	dir, _ := upgradeRepo(t)
	runGit(t, dir, "config", "--local", "tasker.storage", "board")
	stopAt(t, "convert", func() error { return errInterrupt })
	if _, err := Upgrade(dir); !errors.Is(err, errInterrupt) {
		t.Fatalf("Upgrade: %v, want the interrupt", err)
	}

	t.Cleanup(SetUpgradeStepForTest(func(string) error { return nil }))
	if res := upgrade(t, dir); res.State != Upgraded || res.Backup == "" {
		t.Errorf("rerun: %+v, want Upgraded with a backup", res)
	}
	if n := len(backups(t, dir)); n != 2 {
		t.Errorf("%d backups, want 2", n)
	}
}

// The bundle is written under a temporary name and renamed when complete, so
// a backup-*.bundle is always a whole backup; a failed one leaves nothing.
func TestBackupLeavesOnlyWholeBundles(t *testing.T) {
	dir, ids := upgradeRepo(t)
	gitDir := filepath.Join(dir, ".git")
	folder := filepath.Join(gitDir, "tasker")

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + strings.Repeat("c", 64)}); err == nil {
		t.Fatal("a backup of a missing ref succeeded")
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("a failed backup left %v", entries)
	}

	// A step failing after git has written the bundle, before the rename.
	bundled := errors.New("test: stop after the bundle")
	prev := bundleHook
	t.Cleanup(func() { bundleHook = prev })
	bundleHook = func(tmpPath string) error {
		if _, err := os.Stat(tmpPath); err != nil {
			t.Errorf("the hook ran with no bundle at %s: %v", tmpPath, err)
		}
		return bundled
	}
	_, err := backupOldRefs(gitDir, []string{"refs/bugs/" + ids[0]})
	bundleHook = prev
	if !errors.Is(err, bundled) {
		t.Fatalf("backup: %v, want the hook's error", err)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("a backup stopped before the rename left %v", entries)
	}

	path, err := backupOldRefs(gitDir, []string{"refs/bugs/" + ids[0]})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || filepath.Join(folder, entries[0].Name()) != path {
		t.Errorf("the backup folder holds %v, want %s alone", entries, path)
	}
	runGit(t, dir, "bundle", "verify", "--quiet", path)
}

// git-bug's merge needs the user's own identity: one it cannot read stops the
// upgrade with nothing written, naming the identity and the ways out.
func TestUpgradeNamesTheUnreadableOwnIdentity(t *testing.T) {
	dir, ids := upgradeRepo(t)
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+ids[1], "refs/bugs/"+ids[1])
	me := runGit(t, dir, "config", "git-bug.identity")
	head := runGit(t, dir, "rev-parse", "refs/identities/"+me)
	junk := runGitIn(t, dir, "junk\n", "hash-object", "-w", "--stdin")
	tree := runGitIn(t, dir, "100644 blob "+junk+"\tjunk\n", "mktree")
	commit := runGit(t, dir, "commit-tree", tree, "-p", head, "-m", "test: damage")
	runGit(t, dir, "update-ref", "refs/identities/"+me, commit, head)
	testrepoDropOldCache(t, dir)
	before := refValues(t, dir, "refs/bugs", "refs/identities", "refs/remotes")

	_, err := Upgrade(dir)
	if err == nil {
		t.Fatal("Upgrade succeeded with the user's identity unreadable")
	}
	for _, want := range []string{me, "git-bug.identity", "git config --unset git-bug.identity", "tasker upgrade"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not name %s", err, want)
		}
	}
	if out := runGit(t, dir, "for-each-ref", "refs/tasker"); out != "" {
		t.Errorf("refs written under refs/tasker:\n%s", out)
	}
	if got := refValues(t, dir, "refs/bugs", "refs/identities", "refs/remotes"); got != before {
		t.Errorf("old refs\n%s\nwant\n%s", got, before)
	}
}

// A ref in git-bug's outdated 40-hex id format is neither converted nor
// deleted, and the result names it.
func TestUpgradeNamesOutdatedRefs(t *testing.T) {
	dir, ids := upgradeRepo(t)
	outdated := "refs/bugs/" + strings.Repeat("d", 40)
	runGit(t, dir, "update-ref", outdated, "refs/bugs/"+ids[0])
	value := runGit(t, dir, "rev-parse", outdated)

	res := upgrade(t, dir)
	if res.State != Upgraded || !slices.Equal(res.Outdated, []string{outdated}) {
		t.Errorf("result %+v, want Upgraded naming %s as outdated", res, outdated)
	}
	if got := runGit(t, dir, "rev-parse", outdated); got != value {
		t.Errorf("%s = %s, want %s", outdated, got, value)
	}
	snaps, _ := snapshotsOf(t, dir)
	if !slices.ContainsFunc(snaps, func(s task.Snapshot) bool { return s.ID == ids[0] }) {
		t.Errorf("task %s is not on the board: %+v", ids[0], snaps)
	}
}

// A backup-*.tmp an interrupted backup left is removed by the next one; the
// bundles stay.
func TestBackupRemovesStaleTemporaries(t *testing.T) {
	dir, ids := upgradeRepo(t)
	gitDir := filepath.Join(dir, ".git")
	folder := filepath.Join(gitDir, "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(folder, "backup-20260101-000000-123.tmp")
	staleLock := filepath.Join(folder, "backup-20260101-000000-123.tmp.lock")
	kept := filepath.Join(folder, "backup-20260101-000000.bundle")
	for _, f := range []string{stale, staleLock, kept} {
		if err := os.WriteFile(f, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + ids[0]}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{stale, staleLock} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", f, err)
		}
	}
	if b, err := os.ReadFile(kept); err != nil || string(b) != "old" {
		t.Errorf("%s holds %q, %v; want it untouched", kept, b, err)
	}
}

// The stale backup-*.tmp files are found by name, not by a glob over the
// whole path: a repository whose path holds an unclosed [ (a bad pattern)
// still backs up and still loses its stale temporaries.
func TestBackupRemovesStaleTemporariesUnderAPatternPath(t *testing.T) {
	dir, ids := upgradeRepo(t)
	moved := filepath.Join(t.TempDir(), "proj[old")
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	gitDir := filepath.Join(moved, ".git")
	folder := filepath.Join(gitDir, "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(folder, "backup-x.tmp")
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + ids[0]}); err != nil {
		t.Fatalf("backup under %s: %v", moved, err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("%s is still there: %v", stale, err)
	}
}

func TestUserIdentityErrorWording(t *testing.T) {
	broken := errors.New("broken")
	for _, tc := range []struct {
		name string
		ids  []string
		err  error
		has  []string
	}{
		{"one id", []string{"abc"}, broken, []string{
			"cannot read your git-bug identity abc (git-bug.identity)", "broken", "git config --unset git-bug.identity"}},
		{"no id", nil, broken, []string{"cannot read your git-bug identity (git-bug.identity)", "broken"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := userIdentityError(tc.ids, tc.err)
			for _, h := range tc.has {
				if !strings.Contains(got.Error(), h) {
					t.Errorf("%q does not hold %q", got, h)
				}
			}
			if !errors.Is(got, tc.err) {
				t.Errorf("%v does not wrap %v", got, tc.err)
			}
		})
	}
	t.Run("several ids, none read", func(t *testing.T) {
		got := userIdentityError(nil, gbidentity.ErrMultipleIdentitiesSet)
		if !strings.HasPrefix(got.Error(), "tasker: git-bug.identity is set more than once, and") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("several ids", func(t *testing.T) {
		got := userIdentityError([]string{"a", "b"}, gbidentity.ErrMultipleIdentitiesSet)
		want := "tasker: git-bug.identity is set more than once (a, b), and merging the remotes' tasks needs one: multiple user identities set\n" +
			"Keep one with git config --unset-all git-bug.identity and git config git-bug.identity <id>, then run tasker upgrade again."
		if got.Error() != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
		if strings.Contains(got.Error(), "cannot read") {
			t.Errorf("%q says cannot read", got)
		}
		if !errors.Is(got, gbidentity.ErrMultipleIdentitiesSet) {
			t.Errorf("%v does not wrap ErrMultipleIdentitiesSet", got)
		}
	})
}
