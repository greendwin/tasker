package gitbug

import (
	"context"
	"slices"
	"testing"

	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/repository/repotest"
)

func newNode(t *testing.T, s objectStore, tag string, parents ...repository.Hash) repository.Hash {
	t.Helper()
	h, err := storeNode(context.Background(), s, node{Data: dataTree(t, s, tag), Parents: parents})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func names(t *testing.T, s objectStore, h repository.Hash) []string {
	t.Helper()
	es, err := s.ReadTree(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name)
	}
	slices.Sort(out)
	return out
}

// subtree follows a path of tree names from h.
func subtree(t *testing.T, s objectStore, h repository.Hash, path ...string) repository.Hash {
	t.Helper()
	for _, p := range path {
		es, err := s.ReadTree(context.Background(), h)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range es {
			if e.Name == p {
				h, found = e.Hash, true
			}
		}
		if !found {
			t.Fatalf("no %q in tree", p)
		}
	}
	return h
}

const keyK = "ab12cd34"

func sorted(h ...repository.Hash) []string {
	var out []string
	for _, x := range h {
		out = append(out, string(x))
	}
	slices.Sort(out)
	return out
}

func TestBoardWithHeadAddsAncestors(t *testing.T) {
	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	n1 := newNode(t, r, "1")
	n2 := newNode(t, r, "2", n1)
	n3 := newNode(t, r, "3", n2)
	root, err := boardWithHead(ctx, r, "", "bugs", keyK, n3)
	if err != nil {
		t.Fatal(err)
	}
	heads, err := boardHeads(ctx, r, root, "bugs")
	if err != nil || len(heads) != 1 || heads[keyK] != n3 {
		t.Fatalf("heads %v err %v", heads, err)
	}
	if got := names(t, r, subtree(t, r, root, "bugs", "ab", keyK, "nodes")); !slices.Equal(got, sorted(n1, n2, n3)) {
		t.Fatalf("nodes %v", got)
	}
}

func TestBoardWithHeadStopsAtKnownNodes(t *testing.T) {
	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	n1 := newNode(t, r, "1")
	n2 := newNode(t, r, "2", n1)
	n3 := newNode(t, r, "3", n2)
	root, _ := boardWithHead(ctx, r, "", "bugs", keyK, n3)
	n4 := newNode(t, r, "4", n3)
	n2b := newNode(t, r, "2b")
	n5 := newNode(t, r, "5", n4, n2b)
	root, err := boardWithHead(ctx, r, root, "bugs", keyK, n5)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, r, subtree(t, r, root, "bugs", "ab", keyK, "nodes")); !slices.Equal(got, sorted(n1, n2, n3, n4, n5, n2b)) {
		t.Fatalf("nodes %v", got)
	}
	heads, _ := boardHeads(ctx, r, root, "bugs")
	if heads[keyK] != n5 {
		t.Fatalf("head %v", heads)
	}
}

func TestBoardIsShardedByIdPrefix(t *testing.T) {
	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	n := newNode(t, r, "1")
	root, err := boardWithHead(ctx, r, "", "bugs", keyK, n)
	if err != nil {
		t.Fatal(err)
	}
	entity := subtree(t, r, root, "bugs", "ab", keyK)
	if got := names(t, r, entity); !slices.Equal(got, []string{"head", "nodes"}) {
		t.Fatalf("entity entries %v", got)
	}
	b, err := readBlob(ctx, r, subtree(t, r, entity, "head"))
	if err != nil || string(b) != string(n)+"\n" {
		t.Fatalf("head blob %q %v", b, err)
	}
}

func TestBoardKeepsOtherNamespaces(t *testing.T) {
	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	root := repository.Hash("")
	want := map[string]string{"bugs": "aa11", "identities": "bb22", "update-ref": "cc33"}
	heads := map[string]repository.Hash{}
	for ns, k := range want {
		n := newNode(t, r, ns)
		heads[ns] = n
		var err error
		if root, err = boardWithHead(ctx, r, root, ns, k, n); err != nil {
			t.Fatal(err)
		}
	}
	for ns, k := range want {
		got, err := boardHeads(ctx, r, root, ns)
		if err != nil || len(got) != 1 || got[k] != heads[ns] {
			t.Fatalf("%s: %v %v", ns, got, err)
		}
	}
	if got := names(t, r, root); !slices.Equal(got, []string{"bugs", "identities", "update-ref"}) {
		t.Fatalf("root %v", got)
	}
}

func TestBoardWithoutDropsTheFolder(t *testing.T) {
	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	n := newNode(t, r, "1")
	other := newNode(t, r, "o")
	root, _ := boardWithHead(ctx, r, "", "bugs", keyK, n)
	root, _ = boardWithHead(ctx, r, root, "identities", "ff00", other)
	next, changed, err := boardWithout(ctx, r, root, "bugs", keyK)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if got := names(t, r, next); !slices.Equal(got, []string{"identities"}) {
		t.Fatalf("root %v", got)
	}
	again, changed, err := boardWithout(ctx, r, next, "bugs", keyK)
	if err != nil || changed || again != next {
		t.Fatalf("second: %v %v %v", again, changed, err)
	}
}

func TestBoardDepthIsConstant(t *testing.T) {
	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	var prev []repository.Hash
	var all []repository.Hash
	for i := range 50 {
		h := newNode(t, r, string(rune('A'+i)), prev...)
		prev = []repository.Hash{h}
		all = append(all, h)
	}
	root, err := boardWithHead(ctx, r, "", "bugs", keyK, all[49])
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, r, subtree(t, r, root, "bugs", "ab", keyK, "nodes")); !slices.Equal(got, sorted(all...)) {
		t.Fatalf("nodes %d", len(got))
	}
}

func TestEntityPathRejectsShortKeys(t *testing.T) {
	if _, err := entityPath("bugs", "a"); err == nil {
		t.Fatal("want error")
	}
	if p, err := entityPath("bugs", "ab12"); err != nil || p != "bugs/ab/ab12" {
		t.Fatalf("%q %v", p, err)
	}
}
