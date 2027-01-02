package gitbug

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository/repotest"

	"github.com/greendwin/tasker/internal/testrepo"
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
	t.Parallel()

	ctx := context.Background()
	r := repotest.NewGoGitRepo(t, false)
	n1 := newNode(t, r, "1")
	n2 := newNode(t, r, "2", n1)
	n3 := newNode(t, r, "3", n2)
	root, err := boardWithHead(ctx, r, "", "bugs", keyK, n3)
	if err != nil {
		t.Fatal(err)
	}
	heads, err := boardHeads(ctx, r, boardRefName, root, "bugs")
	if err != nil || len(heads) != 1 || heads[keyK] != n3 {
		t.Fatalf("heads %v err %v", heads, err)
	}
	if got := names(t, r, subtree(t, r, root, "bugs", "ab", keyK, "nodes")); !slices.Equal(got, sorted(n1, n2, n3)) {
		t.Fatalf("nodes %v", got)
	}
}

func TestBoardWithHeadStopsAtKnownNodes(t *testing.T) {
	t.Parallel()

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
	heads, _ := boardHeads(ctx, r, boardRefName, root, "bugs")
	if heads[keyK] != n5 {
		t.Fatalf("head %v", heads)
	}
}

// Many heads at once give the board that setting them one by one does.
func TestBoardWithHeadsIsOneByOne(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := repotest.NewGoGitRepo(t, false)
	before, heads := shardedBoard(t, r, 3)
	next := map[string]repository.Hash{
		"0001": newNode(t, r, "2", heads["0001"]),
		"0101": newNode(t, r, "2", heads["0101"]),
		"0103": newNode(t, r, "new"),
		"ff01": newNode(t, r, "new shard"),
	}
	want := before
	for key, h := range next {
		var err error
		if want, err = boardWithHead(ctx, r, want, "bugs", key, h); err != nil {
			t.Fatal(err)
		}
	}
	s := &countingStore{objectStore: r}
	got, err := boardWithHeads(ctx, s, before, "bugs", next)
	if err != nil || got != want {
		t.Fatalf("got %s, %v; want %s", got, err, want)
	}
	// The root and bugs, 2 shards, 2 folders with nodes, and 4 new nodes.
	if s.trees > 12 {
		t.Errorf("%d tree reads", s.trees)
	}
	if got, err := boardWithHeads(ctx, r, before, "bugs", nil); err != nil || got != before {
		t.Errorf("no heads: %s, %v; want %s", got, err, before)
	}
	if _, err := boardWithHeads(ctx, r, before, "bugs", map[string]repository.Hash{"a": heads["0001"]}); err == nil {
		t.Error("a key too short to shard gave no error")
	}
}

func TestBoardIsShardedByIdPrefix(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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
		got, err := boardHeads(ctx, r, boardRefName, root, ns)
		if err != nil || len(got) != 1 || got[k] != heads[ns] {
			t.Fatalf("%s: %v %v", ns, got, err)
		}
	}
	if got := names(t, r, root); !slices.Equal(got, []string{"bugs", "identities", "update-ref"}) {
		t.Fatalf("root %v", got)
	}
}

func TestBoardWithoutDropsTheFolder(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

	if _, err := entityPath("bugs", "a"); err == nil {
		t.Fatal("want error")
	}
	if p, err := entityPath("bugs", "ab12"); err != nil || p != "bugs/ab/ab12" {
		t.Fatalf("%q %v", p, err)
	}
}

func TestEntityPathRefusesBadNames(t *testing.T) {
	t.Parallel()

	for _, c := range [][2]string{
		{"", "ab12"}, {"bu/gs", "ab12"}, {"bugs", "ab/12"},
		{"bugs", "ab\x0012"}, {"bugs", "ab\n12"}, {"bu\tgs", "ab12"}, {"bugs", "ab\x7f12"},
		{".", "ab12"}, {"..", "ab12"}, {"bugs", "."}, {"bugs", ".."},
	} {
		if _, err := entityPath(c[0], c[1]); !errors.Is(err, errBadEntityName) {
			t.Errorf("entityPath(%q, %q) = %v, want errBadEntityName", c[0], c[1], err)
		}
	}
	if p, err := entityPath("bugs", "ab12"); err != nil || p != "bugs/ab/ab12" {
		t.Fatalf("%q %v", p, err)
	}
}

// gitIn runs git in dir with a temporary index, so the repository's own is untouched.
func gitIn(t *testing.T, dir, index, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+index,
		"GIT_AUTHOR_NAME=Test User", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test User", "GIT_COMMITTER_EMAIL=test@example.com")
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func TestBrokenBoardRefNamesTheRef(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	createTask(t, dir, "A")
	index := filepath.Join(t.TempDir(), "index")
	blob := gitIn(t, dir, index, "x", "hash-object", "-w", "--stdin")
	gitIn(t, dir, index, "", "update-ref", "refs/tasker/data", blob)

	_, err := openStorage(t, dir).ListRefs(context.Background(), "bugs")
	if err == nil || !strings.Contains(err.Error(), "refs/tasker/data") {
		t.Fatalf("err = %v, want it to name refs/tasker/data", err)
	}
}

func TestMalformedHeadNamesTheEntity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := createTask(t, dir, "A")
	index := filepath.Join(t.TempDir(), "index")
	tip := gitIn(t, dir, index, "", "rev-parse", "refs/tasker/data")
	gitIn(t, dir, index, "", "read-tree", tip)
	junk := gitIn(t, dir, index, "junk\n", "hash-object", "-w", "--stdin")
	gitIn(t, dir, index, "", "update-index", "--add", "--cacheinfo",
		"100644,"+junk+",bugs/"+id[:2]+"/"+id+"/head")
	tree := gitIn(t, dir, index, "", "write-tree")
	next := gitIn(t, dir, index, "", "commit-tree", "-p", tip, "-m", "test: junk head", tree)
	gitIn(t, dir, index, "", "update-ref", "refs/tasker/data", next, tip)

	s := openStorage(t, dir)
	for name, call := range map[string]func() error{
		"ListRefs":   func() error { _, err := s.ListRefs(context.Background(), "bugs"); return err },
		"ResolveRef": func() error { _, err := s.ResolveRef(context.Background(), "bugs", id); return err },
	} {
		err := call()
		if err == nil || !strings.Contains(err.Error(), "refs/tasker/data") || !strings.Contains(err.Error(), id) {
			t.Errorf("%s: err = %v, want it to name refs/tasker/data and %s", name, err, id)
		}
	}
}
