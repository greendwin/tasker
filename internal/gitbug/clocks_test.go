package gitbug

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// wantOnlyDamaged checks that Snapshots gives readable, and damaged as the
// only unreadable task.
func wantOnlyDamaged(t *testing.T, dir, readable, damaged string) []task.Unreadable {
	t.Helper()
	var unreadable []task.Unreadable
	withRepo(t, dir, func(r *Repo) {
		snaps, u, err := r.Snapshots()
		if err != nil {
			t.Fatal(err)
		}
		if got := snapshotIDs(snaps); !slices.Equal(got, []string{readable}) {
			t.Errorf("snapshots = %v, want [%s]", got, readable)
		}
		if len(u) != 1 || u[0].ID != damaged || u[0].Newer {
			t.Errorf("unreadable = %+v, want only %s, damaged", u, damaged)
		}
		unreadable = u
	})
	return unreadable
}

// clocksDir is where the open repository at dir keeps its clock files.
func clocksDir(t *testing.T, dir string) string {
	t.Helper()
	// The clocks live in the common git dir, shared by every worktree.
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--git-common-dir").Output()
	if err != nil {
		t.Fatal(err)
	}
	common := strings.TrimSpace(string(out))
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	namespace := oldNamespace
	if testrepo.BoardStorage() {
		namespace = boardNamespace
	}
	return filepath.Join(common, namespace, "clocks")
}

func TestFreshCacheOpensWithADamagedTask(t *testing.T) {
	dir := testrepo.New(t)
	a, b := createTask(t, dir, "A"), createTask(t, dir, "B")
	testrepo.Damage(t, dir, a)
	testrepo.DropCache(t, dir)

	// Never loaded, so there is no load error to report.
	want := []task.Unreadable{{ID: a}}
	if got := wantOnlyDamaged(t, dir, b, a); !slices.Equal(got, want) {
		t.Errorf("unreadable = %+v, want %+v", got, want)
	}
}

func TestCorruptClockIsRebuiltPastADamagedTask(t *testing.T) {
	dir := testrepo.New(t)
	a, b := createTask(t, dir, "A"), createTask(t, dir, "B")
	withRepo(t, dir, func(*Repo) {})
	testrepo.Damage(t, dir, a)

	// The task cache indexed A before it was damaged, so A is reported with
	// its load error rather than as never loaded.
	clock := filepath.Join(clocksDir(t, dir), "bugs-edit")
	if _, err := os.Stat(clock); err != nil {
		t.Fatalf("the edit clock is not where the test expects it: %v", err)
	}
	if err := os.WriteFile(clock, []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}

	wantOnlyDamaged(t, dir, b, a)
}

func TestRebuiltClocksCoverTheReadableTasks(t *testing.T) {
	dir := testrepo.New(t)
	a := createTask(t, dir, "A")
	b := createTask(t, dir, "B")
	testrepo.Damage(t, dir, a)
	testrepo.DropCache(t, dir)

	withRepo(t, dir, func(r *Repo) {
		ctx := context.Background()
		head, err := r.git.ResolveRef(ctx, bugsNamespace, b)
		if err != nil {
			t.Fatal(err)
		}
		create, edit, err := entityClocks(ctx, r.git, head)
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]uint64{"bugs-create": uint64(create), "bugs-edit": uint64(edit)} {
			clock, err := r.git.GetClock(name)
			if err != nil {
				t.Fatalf("GetClock(%s): %v", name, err)
			}
			got, err := clock.Time()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if uint64(got) < want {
				t.Errorf("%s = %d, want at least %d", name, got, want)
			}
		}
	})
}

func TestFreshCacheWithOnlyADamagedTaskStillWrites(t *testing.T) {
	dir := testrepo.New(t)
	a := createTask(t, dir, "A")
	testrepo.Damage(t, dir, a)
	testrepo.DropCache(t, dir)

	withRepo(t, dir, func(r *Repo) {
		if _, err := r.Create("new", "", nil); err != nil {
			t.Fatalf("Create: %v", err)
		}
	})
}

// Both opens rebuild the missing clocks at once. The task cache is kept: two
// opens building a fresh one at once can fail in git-bug's index (SQLITE_BUSY),
// which is not the clocks' doing.
func TestConcurrentClockRebuildsBothSucceed(t *testing.T) {
	dir := testrepo.New(t)
	createTask(t, dir, "A")
	createTask(t, dir, "B")
	if err := os.RemoveAll(clocksDir(t, dir)); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := Open(dir)
			if err == nil {
				err = r.Close()
			}
			errs[i] = err
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("Open %d: %v", i, err)
		}
	}
}
