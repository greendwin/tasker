package gitbug

import (
	"context"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/testrepo"
)

// subscribeBoard subscribes a boardSource over dir's board to namespaces.
func subscribeBoard(t *testing.T, dir string, namespaces ...string) <-chan repository.Change {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	src := boardSource{
		inner:   repository.NewAutoSource(filepath.Join(dir, ".git"), 50*time.Millisecond),
		storage: openStorage(t, dir),
	}
	ch, err := src.Subscribe(ctx, namespaces)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

func TestBoardSourceNamesTheChangedTask(t *testing.T) {
	dir := testrepo.New(t)
	ch := subscribeBoard(t, dir, "bugs")

	key := hexKey(t)
	writer := openStorage(t, dir)
	commit, err := writer.StoreCommit(context.Background(), emptyTreeForTest(t, writer))
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.UpdateRef(context.Background(), "bugs", key, "", commit); err != nil {
		t.Fatal(err)
	}

	select {
	case c := <-ch:
		if got := c.Keys["bugs"]; !slices.Equal(got, []string{key}) {
			t.Errorf("Keys[bugs] = %v, want [%s]", got, key)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no change")
	}
}

func TestPeriodicBackstopSeesAMissedChange(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("the backstop is a board storage fix")
	}
	old := backstopPeriod
	backstopPeriod = 50 * time.Millisecond
	t.Cleanup(func() { backstopPeriod = old })

	dir := testrepo.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	// Only the periodic source feeds this boardSource, so a Change can arrive
	// through the backstop alone.
	src := boardSource{inner: repository.Periodic(backstopPeriod), storage: openStorage(t, dir)}
	ch, err := src.Subscribe(ctx, []string{"bugs"})
	if err != nil {
		t.Fatal(err)
	}

	other, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := other.Create("missed by fsnotify", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = other.Close()

	select {
	case c := <-ch:
		if !slices.Contains(c.Keys["bugs"], id) {
			t.Errorf("Keys[bugs] = %v, want it to name %s", c.Keys["bugs"], id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no change")
	}
}

// silentSource is a ChangeSource that never reports anything, a watcher that
// misses every change.
type silentSource struct{}

func (silentSource) Subscribe(ctx context.Context, _ []string) (<-chan repository.Change, error) {
	ch := make(chan repository.Change)
	go func() { <-ctx.Done(); close(ch) }()
	return ch, nil
}

// countingSource is inner, counting the subscriptions made to it.
type countingSource struct {
	inner      repository.ChangeSource
	subscribed *atomic.Int32
}

func (s countingSource) Subscribe(ctx context.Context, namespaces []string) (<-chan repository.Change, error) {
	s.subscribed.Add(1)
	return s.inner.Subscribe(ctx, namespaces)
}

func TestBoardWatcherHasABackstop(t *testing.T) {
	old := backstopPeriod
	backstopPeriod = 50 * time.Millisecond
	t.Cleanup(func() { backstopPeriod = old })

	dir := newBoardRepo(t)
	var subscribed atomic.Int32
	r, err := openWatching(dir, func(string) repository.ChangeSource {
		return countingSource{inner: silentSource{}, subscribed: &subscribed}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })

	createTask(t, dir, "created by another process")

	select {
	case <-r.Changed():
	case <-time.After(2 * time.Second):
		t.Fatal("no change: the board watcher has no backstop")
	}
	// The backstop is merged with the source open was given, not put in its
	// place: that source is still watched.
	if subscribed.Load() == 0 {
		t.Error("the source open was given was never subscribed to")
	}
}

func TestBoardSourceIgnoresOtherNamespaces(t *testing.T) {
	dir := testrepo.New(t)
	ch := subscribeBoard(t, dir, "bugs")

	writer := openStorage(t, dir)
	commit, err := writer.StoreCommit(context.Background(), emptyTreeForTest(t, writer))
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.UpdateRef(context.Background(), "identities", hexKey(t), "", commit); err != nil {
		t.Fatal(err)
	}

	select {
	case c := <-ch:
		t.Errorf("unexpected change %v", c)
	case <-time.After(300 * time.Millisecond):
	}
}

func emptyTreeForTest(t *testing.T, s *boardStorage) repository.Hash {
	t.Helper()
	h, err := s.StoreTree(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return h
}
