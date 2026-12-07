// Package testrepo creates throwaway git repositories for tests.
//
// TASKER_TEST_STORAGE=board runs a suite on the board storage: every
// repository New and NewBare create has tasker.storage=board set.
package testrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// BoardStorage reports whether the tests run on the board storage
// (TASKER_TEST_STORAGE=board); New and NewBare then set tasker.storage=board.
func BoardStorage() bool {
	return os.Getenv("TASKER_TEST_STORAGE") == "board"
}

// New creates a temporary git repository with user.name and user.email set,
// and returns its working directory. The repository and every environment
// override are undone by t.Cleanup.
func New(t *testing.T) string {
	t.Helper()

	dir := NewBare(t)
	git(t, dir, "config", "user.name", "Test User")
	git(t, dir, "config", "user.email", "test@example.com")
	return dir
}

// NewBare is New without the identity configuration: the repository exists but
// no user.name or user.email can be found for it.
//
// Note that "bare" here means "without an identity", not a git bare repository:
// the returned directory does have a working tree.
func NewBare(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	// Keep the developer's own git configuration out of the test: go-git reads
	// the global config through the home directory, and the git binary reads it
	// through these variables too.
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)

	dir := t.TempDir()
	git(t, dir, "init", "--quiet")
	if BoardStorage() {
		git(t, dir, "config", "tasker.storage", "board")
	}
	return dir
}

// WriteCount is how many separate writes built task id, on either storage:
// the commits of refs/bugs/<id> on the old one, the nodes in the task's
// nodes/ folder of refs/tasker/data on the board.
func WriteCount(t *testing.T, dir, id string) int {
	t.Helper()

	if !BoardStorage() {
		out := output(t, dir, "rev-list", "--count", "refs/bugs/"+id)
		n, err := strconv.Atoi(out)
		if err != nil {
			t.Fatalf("parsing %q: %v", out, err)
		}
		return n
	}
	out := output(t, dir, "ls-tree", "refs/tasker/data:"+boardPath(t, id)+"/nodes")
	if out == "" {
		return 0
	}
	return len(strings.Split(out, "\n"))
}

// TaskStored reports whether task id is still in storage: refs/bugs/<id> on
// the old one, its folder in refs/tasker/data on the board.
func TaskStored(t *testing.T, dir, id string) bool {
	t.Helper()

	var cmd *exec.Cmd
	if BoardStorage() {
		cmd = exec.Command("git", "cat-file", "-e", "refs/tasker/data:"+boardPath(t, id))
	} else {
		cmd = exec.Command("git", "show-ref", "--verify", "--quiet", "refs/bugs/"+id)
	}
	cmd.Dir = dir
	return cmd.Run() == nil
}

// boardPath is task id's folder in the board tree: bugs/<id[0:2]>/<id>.
func boardPath(t *testing.T, id string) string {
	t.Helper()
	if len(id) < 2 {
		t.Fatalf("task id %q is too short to have a board folder", id)
	}
	return "bugs/" + id[:2] + "/" + id
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
}

// output runs git and returns its trimmed standard output.
func output(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v in %s: %v", args, dir, err)
	}
	return strings.TrimSpace(string(out))
}

// BoardFolder is the tree hash of task id's folder in refs/tasker/data.
func BoardFolder(t *testing.T, dir, id string) string {
	t.Helper()
	return output(t, dir, "rev-parse", "refs/tasker/data:"+boardPath(t, id))
}

// DropCache removes the local storage the board and git-bug keep in the git
// directory, as on a fresh clone.
func DropCache(t *testing.T, dir string) {
	t.Helper()
	gitDir := output(t, dir, "rev-parse", "--absolute-git-dir")
	for _, name := range []string{"tasker", "git-bug"} {
		if err := os.RemoveAll(filepath.Join(gitDir, name)); err != nil {
			t.Fatal(err)
		}
	}
}

// MakeNewer makes task id look as if a newer tasker wrote it (board only): a
// node with marker "2\n", the head node's data and the head as parent becomes
// its head, in a new board commit. restore points the head back at the old
// node in another commit, on top of whatever the board is by then.
func MakeNewer(t *testing.T, dir, id string) (restore func()) {
	t.Helper()
	return makeNewer(t, dir, "bugs", id)
}

// MakeNewerIdentity is MakeNewer for the identity id.
func MakeNewerIdentity(t *testing.T, dir, id string) (restore func()) {
	t.Helper()
	return makeNewer(t, dir, "identities", id)
}

func makeNewer(t *testing.T, dir, ns, id string) func() {
	t.Helper()
	folder := ns + "/" + id[:2] + "/" + id
	tip := output(t, dir, "rev-parse", "refs/tasker/data")
	old := output(t, dir, "cat-file", "blob", tip+":"+folder+"/head")
	data := output(t, dir, "rev-parse", old+":data")

	marker := hashBlob(t, dir, "2\n")
	parents := hashBlob(t, dir, old+"\n")
	mk := exec.Command("git", "mktree")
	mk.Dir = dir
	mk.Stdin = strings.NewReader("100644 blob " + marker + "\ttasker-node\n" +
		"040000 tree " + data + "\tdata\n" +
		"100644 blob " + parents + "\tparents\n")
	out, err := mk.Output()
	if err != nil {
		t.Fatalf("git mktree: %v", err)
	}
	newer := strings.TrimSpace(string(out))

	boardCommit(t, dir, folder, newer, newer)
	return func() {
		t.Helper()
		boardCommit(t, dir, folder, old, "")
	}
}

func hashBlob(t *testing.T, dir, content string) string {
	t.Helper()
	cmd := exec.Command("git", "hash-object", "-w", "--stdin")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(content)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git hash-object: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// boardCommit makes head the head of the entity folder in a new board commit
// on the current tip; addNode, when not empty, is a node tree added to its
// nodes/. It works on a temporary index so the repository's own is untouched.
func boardCommit(t *testing.T, dir, folder, head, addNode string) {
	t.Helper()
	index := filepath.Join(t.TempDir(), "index")
	run := func(stdin string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+index,
			"GIT_AUTHOR_NAME=Test User", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test User", "GIT_COMMITTER_EMAIL=test@example.com")
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v in %s: %v", args, dir, err)
		}
		return strings.TrimSpace(string(out))
	}
	tip := output(t, dir, "rev-parse", "refs/tasker/data")
	run("", "read-tree", tip)
	if addNode != "" {
		run("", "read-tree", "--prefix="+folder+"/nodes/"+addNode+"/", addNode)
	}
	blob := hashBlob(t, dir, head+"\n")
	run("", "update-index", "--add", "--cacheinfo", "100644,"+blob+","+folder+"/head")
	tree := run("", "write-tree")
	next := run("", "commit-tree", "-p", tip, "-m", "test: move a head", tree)
	run("", "update-ref", "refs/tasker/data", next, tip)
}

// Damage makes task id unreadable to git-bug on either storage: a new head
// whose git-bug data is a tree holding one blob, junk (and an edit clock, so
// that only loading the entity fails). On the board the head
// is a version-1 node with that data and the old head as parent; on the old
// storage it is a commit with that tree on refs/bugs/<id>. It writes through
// git plumbing because the board refuses a head that is not a valid node.
func Damage(t *testing.T, dir, id string) {
	t.Helper()
	junk := hashBlob(t, dir, "junk\n")
	mkTree := func(entries string) string {
		cmd := exec.Command("git", "mktree")
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(entries)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git mktree: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	// The edit-clock entry keeps git-bug's clock scan, which a rebuilt local
	// storage runs over every entity before anything is loaded, from failing
	// Open; the junk blob alone is what makes the entity unloadable.
	bad := mkTree("100644 blob " + hashBlob(t, dir, "") + "\tedit-clock-1\n" +
		"100644 blob " + junk + "\tjunk\n")

	if !BoardStorage() {
		old := output(t, dir, "rev-parse", "refs/bugs/"+id)
		commit := exec.Command("git", "commit-tree", bad, "-p", old, "-m", "test: damage")
		commit.Dir = dir
		commit.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test User", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test User", "GIT_COMMITTER_EMAIL=test@example.com")
		out, err := commit.Output()
		if err != nil {
			t.Fatalf("git commit-tree: %v", err)
		}
		git(t, dir, "update-ref", "refs/bugs/"+id, strings.TrimSpace(string(out)), old)
		return
	}

	folder := boardPath(t, id)
	tip := output(t, dir, "rev-parse", "refs/tasker/data")
	old := output(t, dir, "cat-file", "blob", tip+":"+folder+"/head")
	marker := hashBlob(t, dir, "1\n")
	parents := hashBlob(t, dir, old+"\n")
	node := mkTree("100644 blob " + marker + "\ttasker-node\n" +
		"040000 tree " + bad + "\tdata\n" +
		"100644 blob " + parents + "\tparents\n")
	boardCommit(t, dir, folder, node, node)
}
