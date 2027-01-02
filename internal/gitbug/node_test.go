package gitbug

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository/repotest"

	"github.com/greendwin/tasker/internal/testrepo"
)

// dataTree stores a one-blob tree standing in for a node's data tree.
func dataTree(t *testing.T, s objectStore, content string) repository.Hash {
	t.Helper()
	blob, err := s.StoreData(context.Background(), []byte(content))
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.StoreTree(context.Background(), []repository.TreeEntry{
		{ObjectType: repository.Blob, Hash: blob, Name: "ops"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestNodeRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	d := dataTree(t, r, "d")
	p1 := dataTree(t, r, "p1")
	p2 := dataTree(t, r, "p2")

	want := node{Data: d, Parents: []repository.Hash{p1, p2}, Signature: []byte("sig")}
	h, err := storeNode(ctx, r, want)
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := readNode(ctx, r, h)
	if err != nil || !ok {
		t.Fatalf("readNode: ok=%v err=%v", ok, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	unsigned, err := storeNode(ctx, r, node{Data: d})
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err = readNode(ctx, r, unsigned)
	if err != nil || !ok || got.Signature != nil || len(got.Parents) != 0 || got.Data != d {
		t.Fatalf("unsigned root: %+v ok=%v err=%v", got, ok, err)
	}
}

func TestRootNodeHasNoParentsEntry(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	d := dataTree(t, r, "d")
	h, err := storeNode(ctx, r, node{Data: d})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := r.ReadTree(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"data", "tasker-node"}) {
		t.Fatalf("names = %v", names)
	}
}

func TestSameNodeSameHash(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	var hashes []repository.Hash
	for range 2 {
		r := repotest.NewGoGitRepo(t, false)
		d := dataTree(t, r, "d")
		p := dataTree(t, r, "p")
		h, err := storeNode(ctx, r, node{Data: d, Parents: []repository.Hash{p}})
		if err != nil {
			t.Fatal(err)
		}
		hashes = append(hashes, h)
	}
	if hashes[0] != hashes[1] {
		t.Fatalf("hashes differ: %s vs %s", hashes[0], hashes[1])
	}
}

func TestReadNodeOnPlainTreeIsNotANode(t *testing.T) {
	t.Parallel()

	r := repotest.NewGoGitRepo(t, false)
	h := dataTree(t, r, "x")
	_, ok, err := readNode(context.Background(), r, h)
	if ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestReadNodeRejectsUnknownVersion(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	d := dataTree(t, r, "d")
	marker, err := r.StoreData(ctx, []byte("2\n"))
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.StoreTree(ctx, []repository.TreeEntry{
		{ObjectType: repository.Blob, Hash: marker, Name: nodeMarker},
		{ObjectType: repository.Tree, Hash: d, Name: "data"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = readNode(ctx, r, h)
	if !errors.Is(err, errUnknownNodeVersion) {
		t.Fatalf("err = %v", err)
	}
}

func TestNodeSignedDataIsStable(t *testing.T) {
	t.Parallel()

	d, p1, p2 := repository.Hash("aa"), repository.Hash("bb"), repository.Hash("cc")
	got := string(nodeSignedData(d, []repository.Hash{p1, p2}))
	want := "tasker-node 1\ndata " + string(d) + "\nparent " + string(p1) + "\nparent " + string(p2) + "\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMarkerFolderIsNotANode(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withRepo(t, dir, func(r *Repo) {
		ctx := context.Background()
		empty, err := r.board.StoreTree(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		inner, err := r.board.StoreData(ctx, []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		folder, err := r.board.StoreTree(ctx, []repository.TreeEntry{{ObjectType: repository.Blob, Hash: inner, Name: "f"}})
		if err != nil {
			t.Fatal(err)
		}
		tree, err := r.board.StoreTree(ctx, []repository.TreeEntry{
			{ObjectType: repository.Tree, Hash: folder, Name: nodeMarker},
			{ObjectType: repository.Tree, Hash: empty, Name: nodeDataName},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok, err := readNode(ctx, r.board.objects, tree); ok || err != nil {
			t.Errorf("readNode ok = %v, err = %v", ok, err)
		}
		if newer, ok := r.board.markerIsNewer(ctx, tree); newer || !ok {
			t.Errorf("markerIsNewer newer = %v, ok = %v", newer, ok)
		}
	})
}
