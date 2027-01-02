package gitbug

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func createTask(t *testing.T, dir, title string) string {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	id, err := r.Create(title, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func withRepo(t *testing.T, dir string, f func(r *Repo)) {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = r.Close() }()
	f(r)
}

func TestListRefsHidesANewerEntity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, b := createTask(t, dir, "A"), createTask(t, dir, "B")
	testrepo.MakeNewer(t, dir, a)

	withRepo(t, dir, func(r *Repo) {
		ctx := context.Background()
		refs, err := r.board.ListRefs(ctx, "bugs")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := refs[b]; !ok {
			t.Errorf("B is missing from %v", refs)
		}
		if _, ok := refs[a]; ok {
			t.Errorf("A is listed")
		}
		if _, err := r.board.ResolveRef(ctx, "bugs", a); !errors.Is(err, repository.ErrNotFound) {
			t.Errorf("ResolveRef(A) = %v, want ErrNotFound", err)
		}
		if got := r.board.hidden("bugs"); !slices.Equal(got, []string{a}) {
			t.Errorf("hidden = %v, want [%s]", got, a)
		}
	})
}

func TestNewerEntityFolderSurvivesWrites(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, b := createTask(t, dir, "A"), createTask(t, dir, "B")
	testrepo.MakeNewer(t, dir, a)
	before := testrepo.BoardFolder(t, dir, a)

	withRepo(t, dir, func(r *Repo) {
		if err := r.SetTitle(b, "B2"); err != nil {
			t.Fatal(err)
		}
		if err := r.SetTitle(b, "B3"); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Create("C", "", nil); err != nil {
			t.Fatal(err)
		}
	})
	if after := testrepo.BoardFolder(t, dir, a); after != before {
		t.Errorf("A's folder changed: %s -> %s", before, after)
	}
}

func TestMarkerCheckIsCachedByHead(t *testing.T) {
	dir := testrepo.New(t)
	createTask(t, dir, "A")
	createTask(t, dir, "B")

	var reads atomic.Int32
	readMarkerHook = func() { reads.Add(1) }
	t.Cleanup(func() { readMarkerHook = nil })

	withRepo(t, dir, func(r *Repo) {
		ctx := context.Background()
		// Opening may have listed the heads already: start from a cold cache.
		r.board.mu.Lock()
		r.board.newer = nil
		r.board.mu.Unlock()
		reads.Store(0)
		for range 2 {
			if _, err := r.board.ListRefs(ctx, "bugs"); err != nil {
				t.Fatal(err)
			}
		}
		if got := reads.Load(); got != 2 {
			t.Errorf("marker reads = %d, want 2 (one per head)", got)
		}
	})
}

// A head whose node cannot be read is not hidden, and the failure is not
// cached: the next listing reads it again.
func TestFailedMarkerReadIsNotCached(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	createTask(t, dir, "A")

	withRepo(t, dir, func(r *Repo) {
		missing := repository.Hash(strings.Repeat("0", 40))
		if r.board.isNewer(context.Background(), missing) {
			t.Error("an unreadable head counts as newer")
		}
		r.board.mu.Lock()
		_, cached := r.board.newer[missing]
		r.board.mu.Unlock()
		if cached {
			t.Error("the failed read was cached")
		}
	})
}

func TestNewerEntityIsNotReportedByTheWatcher(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, b := createTask(t, dir, "A"), createTask(t, dir, "B")
	testrepo.MakeNewer(t, dir, a)

	withRepo(t, dir, func(r *Repo) {
		heads := boardSource{storage: r.board}.heads(context.Background(), []string{"bugs"})
		if _, ok := heads["bugs"][a]; ok {
			t.Errorf("A is reported")
		}
		if _, ok := heads["bugs"][b]; !ok {
			t.Errorf("B is not reported")
		}
	})
}

func TestFreshCloneOpensWithANewerEntity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, b := createTask(t, dir, "A"), createTask(t, dir, "B")
	testrepo.MakeNewer(t, dir, a)
	testrepo.DropCache(t, dir)

	withRepo(t, dir, func(r *Repo) {
		refs, err := r.board.ListRefs(context.Background(), "bugs")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := refs[b]; !ok || len(refs) != 1 {
			t.Errorf("refs = %v, want only B", refs)
		}
	})
}

func TestNewerIdentityRefusesToOpen(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	createTask(t, dir, "A")
	var id string
	withRepo(t, dir, func(r *Repo) {
		var err error
		if id, err = r.Identity(); err != nil {
			t.Fatal(err)
		}
	})
	testrepo.MakeNewerIdentity(t, dir, id)

	_, err := Open(dir)
	if !errors.Is(err, ErrNeedsNewer) {
		t.Fatalf("Open error = %v, want ErrNeedsNewer", err)
	}
	if want := "identity " + id[:7] + " uses a newer format"; !strings.Contains(err.Error(), want) {
		t.Errorf("error %q lacks %q", err, want)
	}
}

func TestMissingMarkerIsNotNewer(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	createTask(t, dir, "A")
	withRepo(t, dir, func(r *Repo) {
		ctx := context.Background()
		// A node tree without its marker is damage, not a newer format.
		blob, err := r.board.StoreData(ctx, []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		tree, err := r.board.StoreTree(ctx, []repository.TreeEntry{{ObjectType: repository.Blob, Hash: blob, Name: "data"}})
		if err != nil {
			t.Fatal(err)
		}
		if r.board.isNewer(ctx, tree) {
			t.Error("a head without a marker is newer")
		}
		heads := r.board.visible(ctx, "bugs", map[string]repository.Hash{"aa": tree})
		if len(heads) != 1 || len(r.board.hidden("bugs")) != 0 {
			t.Errorf("heads = %v, hidden = %v", heads, r.board.hidden("bugs"))
		}
	})
}

func snapshotIDs(snaps []task.Snapshot) []string {
	ids := []string{}
	for _, s := range snaps {
		ids = append(ids, s.ID)
	}
	return ids
}

func TestSnapshotsReportsANewerEntity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, b := createTask(t, dir, "A"), createTask(t, dir, "B")
	testrepo.MakeNewer(t, dir, a)
	testrepo.DropCache(t, dir)

	withRepo(t, dir, func(r *Repo) {
		snaps, unreadable, err := r.Snapshots()
		if err != nil {
			t.Fatal(err)
		}
		if got := snapshotIDs(snaps); !slices.Equal(got, []string{b}) {
			t.Errorf("snapshots = %v, want [%s]", got, b)
		}
		want := []task.Unreadable{{ID: a, Newer: true}}
		if !slices.Equal(unreadable, want) {
			t.Errorf("unreadable = %v, want %v", unreadable, want)
		}
	})
}

func TestSnapshotsReportsAnIndexedEntityThatTurnedNewer(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := createTask(t, dir, "A")
	withRepo(t, dir, func(r *Repo) {
		if snaps, _, err := r.Snapshots(); err != nil || len(snaps) != 1 {
			t.Fatalf("first read = %v, %v", snaps, err)
		}
	})
	testrepo.MakeNewer(t, dir, a)

	withRepo(t, dir, func(r *Repo) {
		snaps, unreadable, err := r.Snapshots()
		if err != nil {
			t.Fatal(err)
		}
		if len(snaps) != 0 {
			t.Errorf("snapshots = %v, want none", snaps)
		}
		want := []task.Unreadable{{ID: a, Newer: true}}
		if !slices.Equal(unreadable, want) {
			t.Errorf("unreadable = %v, want %v", unreadable, want)
		}
	})
}

func TestSnapshotsReportsADamagedEntity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, b := createTask(t, dir, "A"), createTask(t, dir, "B")
	withRepo(t, dir, func(r *Repo) {
		if snaps, _, err := r.Snapshots(); err != nil || len(snaps) != 2 {
			t.Fatalf("first read = %v, %v", snaps, err)
		}
	})
	testrepo.Damage(t, dir, a)

	withRepo(t, dir, func(r *Repo) {
		snaps, unreadable, err := r.Snapshots()
		if err != nil {
			t.Fatal(err)
		}
		if got := snapshotIDs(snaps); !slices.Equal(got, []string{b}) {
			t.Errorf("snapshots = %v, want [%s]", got, b)
		}
		if len(unreadable) != 1 || unreadable[0].ID != a || unreadable[0].Newer || unreadable[0].Reason == "" {
			t.Errorf("unreadable = %+v, want A damaged with a reason", unreadable)
		}
	})
}

func TestSnapshotsReportsANeverLoadedDamagedEntity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, b := createTask(t, dir, "A"), createTask(t, dir, "B")
	testrepo.Damage(t, dir, a)
	testrepo.DropCache(t, dir)

	withRepo(t, dir, func(r *Repo) {
		snaps, unreadable, err := r.Snapshots()
		if err != nil {
			t.Fatal(err)
		}
		if got := snapshotIDs(snaps); !slices.Equal(got, []string{b}) {
			t.Errorf("snapshots = %v, want [%s]", got, b)
		}
		if len(unreadable) != 1 || unreadable[0].ID != a || unreadable[0].Newer {
			t.Fatalf("unreadable = %+v, want only A, damaged", unreadable)
		}
		// The reason is shown to the user, who has no git-bug to run.
		if reason := unreadable[0].Reason; !strings.Contains(reason, "no format version found") || strings.Contains(reason, "git-bug") {
			t.Errorf("reason = %q", reason)
		}
	})
}

// A task another process adds after this one opened is on the board but not
// among those listed at the open.
func TestSnapshotsReadsATaskAddedSinceTheOpen(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	want := []string{createTask(t, dir, "A")}
	withRepo(t, dir, func(r *Repo) {
		// Several, as their random ids then rarely sort after A's by luck.
		for _, title := range []string{"B", "C", "D", "E"} {
			want = append(want, createTask(t, dir, title))
		}
		slices.Sort(want)
		snaps, unreadable, err := r.Snapshots()
		if err != nil {
			t.Fatal(err)
		}
		if got := snapshotIDs(snaps); !slices.Equal(got, want) {
			t.Errorf("snapshots = %v, want %v", got, want)
		}
		if len(unreadable) != 0 {
			t.Errorf("unreadable = %+v, want none", unreadable)
		}
	})
}

func TestSnapshotsSkipsAVanishedTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, b := createTask(t, dir, "A"), createTask(t, dir, "B")

	withRepo(t, dir, func(r *Repo) {
		// Nothing is resolved yet, so the cache holds the id but not the
		// entity.
		withRepo(t, dir, func(other *Repo) {
			if err := other.Remove(a); err != nil {
				t.Fatal(err)
			}
		})
		snaps, unreadable, err := r.Snapshots()
		if err != nil {
			t.Fatal(err)
		}
		if got := snapshotIDs(snaps); !slices.Equal(got, []string{b}) {
			t.Errorf("snapshots = %v, want [%s]", got, b)
		}
		if len(unreadable) != 0 {
			t.Errorf("unreadable = %v, want none", unreadable)
		}
	})
}
