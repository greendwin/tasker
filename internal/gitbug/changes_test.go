package gitbug

import (
	"context"
	"path/filepath"
	"slices"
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
