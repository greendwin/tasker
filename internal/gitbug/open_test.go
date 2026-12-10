package gitbug_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

// gitOut runs git in dir and returns its trimmed output.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitRaw runs git in dir and returns its output exactly as printed.
func gitRaw(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// refExists reports whether ref exists in the repository at dir.
func refExists(t *testing.T, dir, ref string) bool {
	t.Helper()
	cmd := exec.Command("git", "show-ref", "--verify", "--quiet", ref)
	cmd.Dir = dir
	return cmd.Run() == nil
}

// setStorage sets tasker.storage in dir's repository; "" unsets it. Each test
// here chooses its storage itself, whatever TASKER_TEST_STORAGE says.
func setStorage(t *testing.T, dir, value string) {
	t.Helper()
	if value != "" {
		git(t, dir, "config", "tasker.storage", value)
		return
	}
	cmd := exec.Command("git", "config", "--unset-all", "tasker.storage")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		// 5: the key was not set.
		if !errors.As(err, &exit) || exit.ExitCode() != 5 {
			t.Fatalf("git config --unset-all tasker.storage: %v\n%s", err, out)
		}
	}
}

func newRepo(t *testing.T, storage string) string {
	t.Helper()
	dir := testrepo.New(t)
	setStorage(t, dir, storage)
	return dir
}

func openRepo(t *testing.T, dir string) *gitbug.Repo {
	t.Helper()
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return r
}

func create(t *testing.T, dir, title string, labels ...string) string {
	t.Helper()
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	id, err := r.Create(title, "", labels)
	if err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
	return id
}

func TestBoardStorageIsOptIn(t *testing.T) {
	dir := newRepo(t, "")
	id := create(t, dir, "Old storage")
	if !refExists(t, dir, "refs/bugs/"+id) {
		t.Error("without tasker.storage: refs/bugs/<id> is missing")
	}
	if refExists(t, dir, "refs/tasker/data") {
		t.Error("without tasker.storage: refs/tasker/data was written")
	}

	dir = newRepo(t, "board")
	id = create(t, dir, "Board storage")
	if refExists(t, dir, "refs/bugs/"+id) {
		t.Error("with tasker.storage=board: refs/bugs/<id> was written")
	}
	if !refExists(t, dir, "refs/tasker/data") {
		t.Error("with tasker.storage=board: refs/tasker/data is missing")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "tasker")); err != nil {
		t.Errorf("with tasker.storage=board: the local storage <gitdir>/tasker: %v", err)
	}
}

func TestBoardRoundTripsThroughOpen(t *testing.T) {
	dir := newRepo(t, "board")
	story := create(t, dir, "Story")
	sub := create(t, dir, "Subtask", "t:parent:"+story)

	r := openRepo(t, dir)
	defer closeRepo(t, r)
	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 2 {
		t.Fatalf("snapshots = %v, want 2", snaps)
	}
	if got := snapshotOf(t, r, story).Title; got != "Story" {
		t.Errorf("story title = %q", got)
	}
	s := snapshotOf(t, r, sub)
	if s.Title != "Subtask" || !sameLabels(s.Labels, []string{"t:parent:" + story}) {
		t.Errorf("subtask = %+v, want its parent link to %s", s, story)
	}
}

func TestBoardCommitsAreOneChain(t *testing.T) {
	dir := newRepo(t, "board")
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	id, err := r.Create("Task", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetLabels(id, []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.SetClosed(id, true); err != nil {
		t.Fatal(err)
	}

	subjects := strings.Split(gitOut(t, dir, "log", "--all", "--format=%s"), "\n")
	count, err := strconv.Atoi(gitOut(t, dir, "rev-list", "--count", "refs/tasker/data"))
	if err != nil {
		t.Fatal(err)
	}
	if len(subjects) != count {
		t.Errorf("git log --all has %d commits, refs/tasker/data %d:\n%s",
			len(subjects), count, strings.Join(subjects, "\n"))
	}
	for _, s := range subjects {
		if !strings.HasPrefix(s, "tasker: ") {
			t.Errorf("commit subject %q does not start with \"tasker: \"", s)
		}
	}
}

func TestConcurrentEditsOfOneTaskBothLand(t *testing.T) {
	dir := newRepo(t, "board")
	id := create(t, dir, "Shared")

	handles := []*gitbug.Repo{openRepo(t, dir), openRepo(t, dir)}
	for _, h := range handles {
		defer closeRepo(t, h)
	}
	const perWriter = 10
	label := func(w, i int) string { return fmt.Sprintf("w%d-%d", w, i) }

	var wg sync.WaitGroup
	errs := make([]error, len(handles))
	for w, h := range handles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range perWriter {
				if err := h.SetLabels(id, []string{label(w, i)}, nil); err != nil {
					errs[w] = err
					return
				}
			}
		}()
	}
	wg.Wait()
	for w, err := range errs {
		if err != nil {
			t.Fatalf("writer %d: %v", w, err)
		}
	}

	for w, h := range handles {
		own := labelsOf(t, h, id)
		for i := range perWriter {
			if !contains(own, label(w, i)) {
				t.Errorf("handle %d does not see its own label %s: %v", w, label(w, i), own)
			}
		}
	}

	fresh := openRepo(t, dir)
	defer closeRepo(t, fresh)
	all := labelsOf(t, fresh, id)
	if len(all) != len(handles)*perWriter {
		t.Errorf("fresh Open sees %d labels, want %d: %v", len(all), len(handles)*perWriter, all)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestOpenRefusesBoardWithOldRefs(t *testing.T) {
	t.Run("local", func(t *testing.T) {
		dir := newRepo(t, "")
		id := create(t, dir, "Old")
		setStorage(t, dir, "board")

		r, err := gitbug.Open(dir)
		if err == nil {
			_ = r.Close()
		}
		if !errors.Is(err, gitbug.ErrOldRefsOnBoard) {
			t.Fatalf("Open = %v, want ErrOldRefsOnBoard", err)
		}
		expectOldRefsMessage(t, err, dir, "refs/bugs/"+id)
		if refExists(t, dir, "refs/tasker/data") {
			t.Error("refs/tasker/data was written")
		}
	})
	t.Run("remote-tracking", func(t *testing.T) {
		dir := newRepo(t, "")
		id := create(t, dir, "Old")
		git(t, dir, "update-ref", "refs/remotes/origin/bugs/"+id, "refs/bugs/"+id)
		for _, ref := range strings.Split(gitOut(t, dir, "for-each-ref", "--format=%(refname)", "refs/bugs", "refs/identities"), "\n") {
			git(t, dir, "update-ref", "-d", ref)
		}
		git(t, dir, "remote", "add", "origin", t.TempDir())
		setStorage(t, dir, "board")

		r, err := gitbug.Open(dir)
		if err == nil {
			_ = r.Close()
		}
		if !errors.Is(err, gitbug.ErrOldRefsOnBoard) {
			t.Fatalf("Open = %v, want ErrOldRefsOnBoard", err)
		}
		expectOldRefsMessage(t, err, dir, "refs/remotes/origin/bugs/"+id)
		if refExists(t, dir, "refs/tasker/data") {
			t.Error("refs/tasker/data was written")
		}
	})
	// A remote removed with its tracking refs left behind (or never
	// configured) still holds old tasks.
	t.Run("remote-tracking, remote not configured", func(t *testing.T) {
		dir := newRepo(t, "")
		id := create(t, dir, "Old")
		git(t, dir, "update-ref", "refs/remotes/gone/identities/"+id, "refs/bugs/"+id)
		for _, ref := range strings.Split(gitOut(t, dir, "for-each-ref", "--format=%(refname)", "refs/bugs", "refs/identities"), "\n") {
			git(t, dir, "update-ref", "-d", ref)
		}
		setStorage(t, dir, "board")

		r, err := gitbug.Open(dir)
		if err == nil {
			_ = r.Close()
		}
		if !errors.Is(err, gitbug.ErrOldRefsOnBoard) {
			t.Fatalf("Open = %v, want ErrOldRefsOnBoard", err)
		}
		expectOldRefsMessage(t, err, dir, "refs/remotes/gone/identities/"+id)
		if refExists(t, dir, "refs/tasker/data") {
			t.Error("refs/tasker/data was written")
		}
	})
	t.Run("beside a board", func(t *testing.T) {
		dir := newRepo(t, "board")
		create(t, dir, "On the board")
		stray := "refs/bugs/" + strings.Repeat("a", 64)
		git(t, dir, "update-ref", stray, "refs/tasker/data")

		err := expectOpenError(t, dir, gitbug.ErrOldRefsOnBoard)
		want := "  " + stray + "\n" +
			"The board already exists. If these are leftovers, delete them with git update-ref -d <ref>; " +
			"to keep them, run git bundle create <file> <ref> first. " +
			"The backup from tasker upgrade is in " + filepath.Join(dir, ".git", "tasker") +
			"; it holds only the refs the upgrade found."
		if !strings.HasSuffix(err.Error(), want) {
			t.Errorf("the message does not end with %q:\n%s", want, err)
		}
	})
	t.Run("many refs", func(t *testing.T) {
		dir := newRepo(t, "")
		for i := range 7 {
			create(t, dir, fmt.Sprintf("Old %d", i))
		}
		setStorage(t, dir, "board")
		total := len(strings.Split(gitOut(t, dir, "for-each-ref", "--format=%(refname)", "refs/bugs", "refs/identities"), "\n"))

		err := expectOpenError(t, dir, gitbug.ErrOldRefsOnBoard)
		listed := 0
		for _, line := range strings.Split(err.Error(), "\n") {
			if strings.HasPrefix(line, "  refs/") {
				listed++
			}
		}
		if listed != 5 {
			t.Errorf("the message lists %d refs, want 5:\n%s", listed, err)
		}
		if want := fmt.Sprintf("  and %d more\n", total-5); !strings.Contains(err.Error(), want) {
			t.Errorf("the message lacks %q:\n%s", want, err)
		}
	})
}

// TestOldRefsErrorTexts pins the way out each old-refs refusal ends with.
func TestOldRefsErrorTexts(t *testing.T) {
	t.Run("no board", func(t *testing.T) {
		dir := newRepo(t, "")
		create(t, dir, "Old")
		setStorage(t, dir, "board")
		err := expectOpenError(t, dir, gitbug.ErrOldRefsOnBoard)
		if want := "Run tasker upgrade to move them onto the board."; !strings.HasSuffix(err.Error(), want) {
			t.Errorf("the message does not end with %q:\n%s", want, err)
		}
	})
	t.Run("board present", func(t *testing.T) {
		dir := newRepo(t, "board")
		create(t, dir, "On the board")
		git(t, dir, "update-ref", "refs/bugs/"+strings.Repeat("a", 64), "refs/tasker/data")
		err := expectOpenError(t, dir, gitbug.ErrOldRefsOnBoard)
		want := "The board already exists. If these are leftovers, delete them with git update-ref -d <ref>; " +
			"to keep them, run git bundle create <file> <ref> first. " +
			"The backup from tasker upgrade is in " + filepath.Join(dir, ".git", "tasker") +
			"; it holds only the refs the upgrade found."
		if !strings.HasSuffix(err.Error(), want) {
			t.Errorf("the message does not end with %q:\n%s", want, err)
		}
	})
	t.Run("staging at the board", func(t *testing.T) {
		dir := newRepo(t, "board")
		create(t, dir, "On the board")
		git(t, dir, "update-ref", "refs/bugs/"+strings.Repeat("a", 64), "refs/tasker/data")
		git(t, dir, "update-ref", "refs/tasker/upgrade", "refs/tasker/data")
		err := expectOpenError(t, dir, gitbug.ErrOldRefsOnBoard)
		if want := "Run tasker upgrade to finish the upgrade."; !strings.HasSuffix(err.Error(), want) {
			t.Errorf("the message does not end with %q:\n%s", want, err)
		}
	})
}

// expectOldRefsMessage checks that the old-refs refusal with no board names
// ref, names the config file that set tasker.storage, and points at tasker
// upgrade.
func expectOldRefsMessage(t *testing.T, err error, dir, ref string) {
	t.Helper()
	for _, s := range []string{"  " + ref + "\n", "unset tasker.storage in " + filepath.Join(dir, ".git", "config")} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("the message lacks %q:\n%s", s, err)
		}
	}
	if want := "Run tasker upgrade to move them onto the board."; !strings.HasSuffix(err.Error(), want) {
		t.Errorf("the message does not end with %q:\n%s", want, err)
	}
}

func TestBoardIsSharedByWorktrees(t *testing.T) {
	dir := newRepo(t, "board")
	git(t, dir, "commit", "--allow-empty", "--quiet", "-m", "init")
	first := create(t, dir, "From main")
	before := gitOut(t, dir, "rev-parse", "refs/tasker/data")

	wt := filepath.Join(t.TempDir(), "wt")
	git(t, dir, "worktree", "add", "--quiet", wt)
	second := create(t, wt, "From worktree")

	if got := gitOut(t, dir, "rev-parse", "refs/tasker/data^"); got != before {
		t.Errorf("the worktree's board commit has parent %s, want the previous tip %s", got, before)
	}
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	if snapshotOf(t, r, second).Title != "From worktree" || snapshotOf(t, r, first).Title != "From main" {
		t.Error("the main worktree does not see both tasks")
	}
	private := gitOut(t, wt, "rev-parse", "--absolute-git-dir")
	if _, err := os.Stat(filepath.Join(private, "tasker")); !os.IsNotExist(err) {
		t.Errorf("the worktree has local storage of its own in %s: %v", private, err)
	}
}

func TestPushedIsFalseOnBoard(t *testing.T) {
	dir := newRepo(t, "board")
	git(t, dir, "remote", "add", "origin", t.TempDir())
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	id, err := r.Create("Task", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if pushed, err := r.Pushed(id); err != nil || pushed {
		t.Errorf("Pushed = %v, %v; want false", pushed, err)
	}
}

func expectOpenError(t *testing.T, dir string, want error) error {
	t.Helper()
	r, err := gitbug.Open(dir)
	if err == nil {
		_ = r.Close()
	}
	if !errors.Is(err, want) {
		t.Fatalf("Open = %v, want %v", err, want)
	}
	return err
}

func TestOpenRefusesUnknownStorage(t *testing.T) {
	appendFile := func(t *testing.T, path, text string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	local := func(dir string) string { return filepath.Join(dir, ".git", "config") }
	tests := []struct {
		name string
		// setup configures dir and returns the config file the error must name.
		setup func(t *testing.T, dir string) string
		want  string
	}{
		{"typo", func(t *testing.T, dir string) string {
			git(t, dir, "config", "tasker.storage", "borad")
			return local(dir)
		}, `"borad"`},
		{"case", func(t *testing.T, dir string) string {
			git(t, dir, "config", "tasker.storage", "Board")
			return local(dir)
		}, `"Board"`},
		{"empty", func(t *testing.T, dir string) string {
			git(t, dir, "config", "tasker.storage", "")
			return local(dir)
		}, `""`},
		{"bare key", func(t *testing.T, dir string) string {
			appendFile(t, local(dir), "[tasker]\n\tstorage\n")
			return local(dir)
		}, "has no value"},
		{"global", func(t *testing.T, dir string) string {
			// testrepo points GIT_CONFIG_GLOBAL at /dev/null; point it at a real file.
			global := filepath.Join(t.TempDir(), ".gitconfig")
			appendFile(t, global, "[tasker]\n\tstorage = legacy\n")
			t.Setenv("GIT_CONFIG_GLOBAL", global)
			return global
		}, `"legacy"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := newRepo(t, "")
			file := tt.setup(t, dir)
			err := expectOpenError(t, dir, gitbug.ErrUnknownStorage)
			for _, s := range []string{tt.want, file, `"board"`} {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("error %q does not mention %s", err, s)
				}
			}
			for _, ref := range []string{"refs/tasker/data", "refs/bugs"} {
				if out := gitOut(t, dir, "for-each-ref", ref); out != "" {
					t.Errorf("%s was written: %s", ref, out)
				}
			}
		})
	}
}

func TestOpenRefusesPartialClone(t *testing.T) {
	for _, storage := range []string{"", "board"} {
		t.Run("storage="+storage+"/partialClone", func(t *testing.T) {
			dir := newRepo(t, storage)
			git(t, dir, "config", "extensions.partialClone", "origin")
			expectOpenError(t, dir, gitbug.ErrPartialClone)
		})
		t.Run("storage="+storage+"/promisor", func(t *testing.T) {
			dir := newRepo(t, storage)
			git(t, dir, "config", "remote.origin.promisor", "true")
			expectOpenError(t, dir, gitbug.ErrPartialClone)
		})
	}
}

func TestOpenRefusesImplicitPartialClone(t *testing.T) {
	for _, storage := range []string{"", "board"} {
		t.Run("storage="+storage, func(t *testing.T) {
			dir := newRepo(t, storage)
			f, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteString("[extensions]\n\tpartialClone\n"); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			expectOpenError(t, dir, gitbug.ErrPartialClone)
		})
	}
}

// initWith runs git init with extra flags in a fresh directory, skipping the
// test when this git does not know them.
func initWith(t *testing.T, flags ...string) string {
	t.Helper()
	testrepo.New(t) // isolates the environment from the developer's config
	dir := t.TempDir()
	cmd := exec.Command("git", append([]string{"init", "--quiet"}, flags...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("git init %v: %v\n%s", flags, err, out)
	}
	return dir
}

func TestOpenRefusesReftable(t *testing.T) {
	v := gitOut(t, t.TempDir(), "version")
	m := regexp.MustCompile(`(\d+)\.(\d+)`).FindStringSubmatch(v)
	if m == nil {
		t.Skipf("cannot read the git version from %q", v)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major < 2 || major == 2 && minor < 45 {
		t.Skipf("%s has no reftable", v)
	}
	dir := initWith(t, "--ref-format=reftable")
	expectOpenError(t, dir, gitbug.ErrReftable)
}

func TestOpenRefusesSHA256(t *testing.T) {
	dir := initWith(t, "--object-format=sha256")
	expectOpenError(t, dir, gitbug.ErrSHA256)
}

// A tasker.storage set through GIT_CONFIG_* has no config file either, so
// the refusal names both places a fileless setting can come from: blaming
// "the command line" alone would send the reader to a command they never typed.
func TestUnknownStorageFromEnvironmentNamesGitCOrEnv(t *testing.T) {
	dir := newRepo(t, "")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "tasker.storage")
	t.Setenv("GIT_CONFIG_VALUE_0", "Board")
	err := expectOpenError(t, dir, gitbug.ErrUnknownStorage)
	if !strings.Contains(err.Error(), "git -c or GIT_CONFIG_* environment variables") {
		t.Errorf("error %q does not name git -c or GIT_CONFIG_*", err)
	}
	if strings.Contains(err.Error(), "the command line") {
		t.Errorf("error %q still blames the command line", err)
	}
}

// refs/tasker/data naming an object the repository does not hold fails Open,
// and the error names the ref.
func TestOpenFailsOnABoardRefToAMissingObject(t *testing.T) {
	dir := testrepo.New(t)
	setStorage(t, dir, "board")
	create(t, dir, "x")
	ref := filepath.Join(gitOut(t, dir, "rev-parse", "--absolute-git-dir"), "refs", "tasker", "data")
	git(t, dir, "pack-refs", "--all", "--prune")
	if err := os.MkdirAll(filepath.Dir(ref), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ref, []byte(strings.Repeat("1", 40)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := gitbug.Open(dir)
	if err == nil {
		_ = r.Close()
		t.Fatal("Open succeeded on a board ref to a missing object")
	}
	if !strings.Contains(err.Error(), "refs/tasker/data") {
		t.Errorf("Open = %v, want it to name refs/tasker/data", err)
	}
}
