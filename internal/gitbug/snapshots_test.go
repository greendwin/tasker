package gitbug

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func snapshotsPath(dir string) string {
	return filepath.Join(dir, ".git", "tasker", snapshotsFile)
}

// readAll is the snapshots a new process reads.
func readAll(t *testing.T, dir string) []task.Snapshot {
	t.Helper()
	var snaps []task.Snapshot
	withRepo(t, dir, func(r *Repo) {
		var unreadable []task.Unreadable
		var err error
		if snaps, unreadable, err = r.Snapshots(); err != nil || len(unreadable) > 0 {
			t.Fatalf("Snapshots: %v, unreadable %v", err, unreadable)
		}
	})
	return snaps
}

// loseObject deletes the loose git object hash, so whatever reads it fails.
func loseObject(t *testing.T, dir, hash string) {
	t.Helper()
	path := filepath.Join(dir, ".git", "objects", hash[:2], hash[2:])
	_ = os.Chmod(path, 0o600) // Windows refuses to delete a read-only file
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// loseTask makes task id impossible to read from git; its head stays.
func loseTask(t *testing.T, dir, id string) {
	t.Helper()
	var data string
	withRepo(t, dir, func(r *Repo) {
		head, err := r.board.ResolveRef(context.Background(), bugsNamespace, id)
		if err != nil {
			t.Fatal(err)
		}
		n, ok, err := readNode(context.Background(), r.board.objects, head)
		if err != nil || !ok {
			t.Fatalf("readNode = %v, %v", ok, err)
		}
		data = n.Data.String()
	})
	loseObject(t, dir, data)
}

func TestAnUnchangedTaskIsNotReadFromGitAgain(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := createTask(t, dir, "A")
	first := readAll(t, dir)
	loseTask(t, dir, a)

	if got := readAll(t, dir); !reflect.DeepEqual(got, first) {
		t.Errorf("second read = %+v, want %+v", got, first)
	}
	withRepo(t, dir, func(r *Repo) {
		if err := r.SetTitle(a, "A2"); err == nil {
			t.Error("a write to a task git cannot read succeeded")
		}
	})
}

func TestKeptSnapshotsAreWhole(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withRepo(t, dir, func(r *Repo) {
		a, err := r.Create("A", "first line\n\nmore: \"ж\"\n", []string{"z", "b"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Create("B", "", nil); err != nil {
			t.Fatal(err)
		}
		for _, err := range []error{
			r.SetLabels(a, []string{"a"}, nil), r.AddComment(a, "one"), r.AddComment(a, "two"), r.SetClosed(a, true),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
	})
	if err := os.Remove(snapshotsPath(dir)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	fromGit, kept := readAll(t, dir), readAll(t, dir)
	if len(fromGit) != 2 || !reflect.DeepEqual(kept, fromGit) {
		t.Errorf("kept = %+v\nfrom git %+v", kept, fromGit)
	}
}

func TestChangedAndNewTasksAreRead(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := createTask(t, dir, "A")
	b := createTask(t, dir, "B")
	readAll(t, dir)
	withRepo(t, dir, func(r *Repo) {
		if err := r.SetTitle(a, "A2"); err != nil {
			t.Fatal(err)
		}
		if err := r.Remove(b); err != nil {
			t.Fatal(err)
		}
	})
	createTask(t, dir, "C")

	titles := func() []string {
		var out []string
		for _, s := range readAll(t, dir) {
			out = append(out, s.Title)
		}
		slices.Sort(out)
		return out
	}
	for range 2 {
		if got := titles(); !slices.Equal(got, []string{"A2", "C"}) {
			t.Errorf("titles = %v, want A2 and C", got)
		}
	}
}

func TestABrokenSnapshotsFileIsRebuilt(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	createTask(t, dir, "A")
	want := readAll(t, dir)
	good, err := os.ReadFile(snapshotsPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	flipped := bytes.Clone(good)
	flipped[len(flipped)-1] ^= 1

	for name, bad := range map[string][]byte{
		"empty": nil, "short": good[:3], "cut": good[:len(good)/2], "flipped": flipped, "text": []byte("not a snapshots file"),
	} {
		if err := os.WriteFile(snapshotsPath(dir), bad, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := readAll(t, dir); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: read %+v, want %+v", name, got, want)
		}
		if now, _ := os.ReadFile(snapshotsPath(dir)); !bytes.Equal(now, good) {
			t.Errorf("%s: the file was not rebuilt", name)
		}
	}
}

func TestAnUnwritableSnapshotsFileIsNoError(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	createTask(t, dir, "A")
	_ = os.Remove(snapshotsPath(dir))
	// A folder that is not empty can be neither read nor replaced as a file.
	if err := os.MkdirAll(filepath.Join(snapshotsPath(dir), "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, dir); len(got) != 1 {
		t.Errorf("read %+v, want one task", got)
	}
	if left, _ := filepath.Glob(snapshotsPath(dir) + ".*"); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestReadingAnUnchangedBoardWritesNoSnapshots(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	createTask(t, dir, "A")
	readAll(t, dir)
	before, err := os.Stat(snapshotsPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, dir)
	after, err := os.Stat(snapshotsPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Error("the file was written again")
	}
}

// A comment's author is an entity of its own: renaming it moves no task.
func TestARenamedAuthorIsRenamedInKeptComments(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withRepo(t, dir, func(r *Repo) {
		a, err := r.Create("A", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.AddComment(a, "hello"); err != nil {
			t.Fatal(err)
		}
	})
	readAll(t, dir)
	withRepo(t, dir, func(r *Repo) {
		ctx := context.Background()
		id, err := r.Identity()
		if err != nil {
			t.Fatal(err)
		}
		who, err := r.cache.Identities().Resolve(ctx, entity.Id(id))
		if err != nil {
			t.Fatal(err)
		}
		if err := who.Mutate(r.git, func(m *identity.Mutator) { m.Name = "Renamed" }); err != nil {
			t.Fatal(err)
		}
		if err := who.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		// Whatever this process believes of the name must not be kept.
		if _, _, err := r.Snapshots(); err != nil {
			t.Fatal(err)
		}
	})
	for range 2 {
		if got := readAll(t, dir)[0].Comments[0].Author; got != "Renamed" {
			t.Errorf("author = %q, want Renamed", got)
		}
	}
}

func TestACallerCannotChangeKeptSnapshots(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withRepo(t, dir, func(r *Repo) {
		if _, err := r.Create("A", "", []string{"x"}); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			snaps, _, err := r.Snapshots()
			if err != nil {
				t.Fatal(err)
			}
			if got := snaps[0].Labels[0]; got != "x" {
				t.Fatalf("label = %q, want x", got)
			}
			snaps[0].Labels[0] = "changed"
		}
	})
}

// A process killed while it saved leaves its temporary file; a later save
// removes it, but not one that may still be written.
func TestSavingSnapshotsRemovesStaleTemporaries(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	createTask(t, dir, "A")
	stale, fresh := snapshotsPath(dir)+".123", snapshotsPath(dir)+".456"
	writeAged(t, stale, staleBackupAge+time.Hour)
	writeAged(t, fresh, time.Minute)
	createTask(t, dir, "B")
	readAll(t, dir)

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("the stale file is still there: %v", err)
	}
	for _, f := range []string{fresh, snapshotsPath(dir)} {
		if _, err := os.Stat(f); err != nil {
			t.Error(err)
		}
	}
}

// A process that kept the board open while another wrote must not save its
// older snapshots over the other's.
func TestAnOlderReadDoesNotReplaceNewerSnapshots(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := createTask(t, dir, "A")
	_ = readAll(t, dir)
	withRepo(t, dir, func(old *Repo) {
		// It has something of its own to save.
		if err := old.SetTitle(a, "A2"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := old.Snapshots(); err != nil {
			t.Fatal(err)
		}
		b := createTask(t, dir, "B")
		_ = readAll(t, dir)
		loseTask(t, dir, b) // only the other's file has it now
	})
	if got := readAll(t, dir); len(got) != 2 {
		t.Errorf("%d tasks, want 2", len(got))
	}
}

// The commits of one command become one when it ends, after its last read. The
// board holds the same, so that read is still saved.
func TestSnapshotsReadInACommandAreSaved(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := createTask(t, dir, "A")
	withRepo(t, dir, func(r *Repo) {
		if err := r.Begin(); err != nil {
			t.Fatal(err)
		}
		for _, title := range []string{"A2", "A3"} {
			if err := r.SetTitle(a, title); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := r.Snapshots(); err != nil {
			t.Fatal(err)
		}
		if warning, err := r.End("two titles", true); warning != nil || err != nil {
			t.Fatal(warning, err)
		}
	})
	loseTask(t, dir, a)
	if got := readAll(t, dir); len(got) != 1 || got[0].Title != "A3" {
		t.Errorf("got %+v, want A3", got)
	}
}
