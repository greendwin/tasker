// Package testrepo creates throwaway git repositories for tests.
package testrepo

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// home is the empty home directory Main points the test binary at, "" before
// Main runs.
var home string

// Main runs a package's tests with the developer's own git configuration out
// of reach, and exits with their status; call it from TestMain. go-git reads
// the global config through the home directory, and the git binary reads it
// through GIT_CONFIG_GLOBAL and GIT_CONFIG_SYSTEM, so every test in the binary
// gets the same empty home and no global or system config.
//
// It is set once per process rather than per test with t.Setenv, which would
// forbid t.Parallel. A test that needs a home of its own can still t.Setenv it
// and stay serial.
func Main(m *testing.M) {
	os.Exit(runMain(m))
}

func runMain(m *testing.M) int {
	dir, err := os.MkdirTemp("", "testrepo-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "testrepo:", err)
		return 1
	}
	defer removeAll(dir)
	// The go tool keeps its caches and env file under HOME by default; pin
	// them where they are now, so a test that runs `go list` follows the
	// user's proxy and flags, and neither refills the temp home with read-only
	// module files nor downloads everything again.
	for k, v := range goVars() {
		if err := os.Setenv(k, v); err != nil {
			fmt.Fprintln(os.Stderr, "testrepo:", err)
			return 1
		}
	}
	// An empty template: git's sample hooks are of no use here, and Windows has
	// refused to delete them right after a test (h9/054e129).
	template := filepath.Join(dir, "git-template")
	if err := os.Mkdir(template, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "testrepo:", err)
		return 1
	}
	for k, v := range map[string]string{
		"GIT_TEMPLATE_DIR":  template,
		"HOME":              dir,
		"USERPROFILE":       dir,
		"XDG_CONFIG_HOME":   filepath.Join(dir, ".config"),
		"GIT_CONFIG_GLOBAL": os.DevNull,
		"GIT_CONFIG_SYSTEM": os.DevNull,
	} {
		if err := os.Setenv(k, v); err != nil {
			fmt.Fprintln(os.Stderr, "testrepo:", err)
			return 1
		}
	}
	// These go before the core.sshCommand a test configures in its repository.
	for _, k := range []string{"GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT"} {
		if err := os.Unsetenv(k); err != nil {
			fmt.Fprintln(os.Stderr, "testrepo:", err)
			return 1
		}
	}
	home = dir
	return m.Run()
}

var goVarNames = []string{"GOPATH", "GOMODCACHE", "GOCACHE", "GOENV"}

// goVars is where the go tool keeps its files, its env file (GOENV: the user's
// proxy and flags) included, before HOME moves; empty when the go tool cannot
// be asked.
func goVars() map[string]string {
	out, err := exec.Command("go", append([]string{"env"}, goVarNames...)...).Output()
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(goVarNames) {
		return nil
	}
	vars := map[string]string{}
	for i, k := range goVarNames {
		if v := strings.TrimSpace(lines[i]); v != "" {
			vars[k] = v
		}
	}
	return vars
}

// removeAll removes dir even when it holds read-only trees, as a module cache
// does: it makes every folder writable first.
func removeAll(dir string) {
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(path, 0o755)
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}

// New creates a temporary git repository with user.name and user.email set,
// and returns its working directory. The repository is removed by t.Cleanup.
// The package's TestMain must call Main.
func New(t *testing.T) string {
	t.Helper()

	return newFrom(t, withIdentity)
}

// NewBare is New without the identity configuration: the repository exists but
// no user.name or user.email can be found for it.
//
// Note that "bare" here means "without an identity", not a git bare repository:
// the returned directory does have a working tree.
func NewBare(t *testing.T) string {
	t.Helper()

	return newFrom(t, noIdentity)
}

// The prepared repositories that New and NewBare copy, by folder name in home.
// Starting git costs 1 ms on Linux but about 0.1 s on Windows, and hundreds of
// tests make a repository.
const (
	withIdentity = "repo-with-identity"
	noIdentity   = "repo-no-identity"
)

var prepareOnce = sync.OnceValue(prepare)

// prepare makes the repositories that tests get copies of.
func prepare() error {
	for name, config := range map[string][][2]string{
		// Windows' 260-character limit: a deep temp path plus git's loose
		// objects and the board's folders can go past it.
		noIdentity: {{"core.longpaths", "true"}},
		withIdentity: {
			{"core.longpaths", "true"}, {"user.name", "Test User"}, {"user.email", "test@example.com"},
		},
	} {
		dir := filepath.Join(home, name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			return err
		}
		runs := [][]string{{"init", "--quiet"}}
		for _, kv := range config {
			runs = append(runs, []string{"config", kv[0], kv[1]})
		}
		for _, args := range runs {
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("git %v in %s: %w\n%s", args, dir, err, out)
			}
		}
	}
	return nil
}

// newFrom is a copy of the prepared repository called name.
func newFrom(t *testing.T, name string) string {
	t.Helper()

	if home == "" {
		t.Fatal("testrepo: the package's TestMain must call testrepo.Main, " +
			"which keeps the developer's git configuration out of the tests")
	}

	// The real path, as git prints it: on macOS t.TempDir() is under the
	// /var -> /private/var symlink, and on Windows it can hold an 8.3 short
	// name (C:\Users\RUNNER~1). EvalSymlinks expanding short names is Go's
	// behaviour, not its documented contract; TestNewReturnsThePathGitPrints
	// fails first if that changes.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := prepareOnce(); err != nil {
		t.Fatal("testrepo:", err)
	}
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(home, name))); err != nil {
		t.Fatal("testrepo:", err)
	}
	return dir
}

// WriteCount is how many separate writes built task id: the nodes in the
// task's nodes/ folder of refs/tasker/data.
func WriteCount(t *testing.T, dir, id string) int {
	t.Helper()

	out := output(t, dir, "ls-tree", "refs/tasker/data:"+boardPath(t, id)+"/nodes")
	if out == "" {
		return 0
	}
	return len(strings.Split(out, "\n"))
}

// TaskStored reports whether task id is still in storage: its folder in
// refs/tasker/data.
func TaskStored(t *testing.T, dir, id string) bool {
	t.Helper()

	cmd := exec.Command("git", "cat-file", "-e", "refs/tasker/data:"+boardPath(t, id))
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

// MakeNewer makes task id look as if a newer tasker wrote it: a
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

// Damage makes task id unreadable to git-bug: a new head whose git-bug data is
// a tree holding one blob, junk, in a version-1 node with the old head as
// parent. It writes through git plumbing because the board refuses a head that
// is not a valid node.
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
	bad := mkTree("100644 blob " + junk + "\tjunk\n")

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
