package gitbug_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

// helperWriterEnv makes TestHelperWriter write to a board instead of
// returning at once: <dir>:<mode>. The mode is everything after the last
// colon, so a Windows dir (C:\...) keeps its own colon; a mode is
// <kind>,<task id>,<prefix> and holds no colon itself.
const helperWriterEnv = "TASKER_HELPER_WRITER"

const (
	// helperLabels: SetLabels on the task, labelWrites times, one label each.
	helperLabels = "labels"
	// helperScopes: scopeCount scopes, each labelling the task twice.
	helperScopes = "scopes"

	labelWrites = 20
	scopeCount  = 10
)

// helperPoll is how often a helper looks for the go signal.
const helperPoll = time.Millisecond

// goFile is the file the helpers wait for before writing, so that both start
// writing together rather than as each process happens to come up.
func goFile(dir string) string { return filepath.Join(dir, ".git", "helper-go") }

// scopeMessage is the message of scope i of the helper with prefix.
func scopeMessage(prefix string, i int) string {
	return fmt.Sprintf("tasker: %s scope %d", prefix, i)
}

// scopeLabel is write w of scope i of the helper with prefix.
func scopeLabel(prefix string, i, w int) string { return fmt.Sprintf("%s-%d-%d", prefix, i, w) }

// startHelpers starts one TestHelperWriter process per mode on the board at
// dir, lets them all write at once, and fails the test unless every one exits
// 0.
func startHelpers(t *testing.T, dir string, modes ...string) {
	t.Helper()
	// Not os.Args[0]: Windows does not find a program by a relative name.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmds := make([]*exec.Cmd, len(modes))
	outs := make([]*strings.Builder, len(modes))
	for i, mode := range modes {
		cmd := exec.Command(self, "-test.run=^TestHelperWriter$", "-test.count=1")
		cmd.Env = append(os.Environ(), helperWriterEnv+"="+dir+":"+mode)
		outs[i] = &strings.Builder{}
		cmd.Stdout = outs[i]
		cmd.Stderr = outs[i]
		if err := cmd.Start(); err != nil {
			// The helpers already started wait for a go signal that will
			// never come; kill them rather than let them poll to their
			// deadline.
			for _, started := range cmds[:i] {
				_ = started.Process.Kill()
				_ = started.Wait()
			}
			t.Fatalf("starting helper %q: %v", mode, err)
		}
		cmds[i] = cmd
	}
	if err := os.WriteFile(goFile(dir), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Errorf("helper %q: %v\n%s", modes[i], err, outs[i])
		}
	}
	if t.Failed() {
		t.FailNow()
	}
}

// assertLinearChain fails unless every board commit has at most one parent
// and only the first has none.
func assertLinearChain(t *testing.T, dir string) {
	t.Helper()
	roots := 0
	for _, line := range strings.Split(gitOut(t, dir, "rev-list", "--parents", boardData), "\n") {
		switch n := len(strings.Fields(line)) - 1; n {
		case 0:
			roots++
		case 1:
		default:
			t.Errorf("commit %s has %d parents", strings.Fields(line)[0], n)
		}
	}
	if roots != 1 {
		t.Errorf("the board has %d root commits, want 1", roots)
	}
}

// assertHasLabels fails unless task id on the board at dir carries every one
// of want.
func assertHasLabels(t *testing.T, dir, id string, want []string) {
	t.Helper()
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	got := labelsOf(t, r, id)
	for _, l := range want {
		if !contains(got, l) {
			t.Errorf("task %s lacks label %s: %v", id, l, got)
		}
	}
}

func labelSeries(prefix string, n int) []string {
	var out []string
	for i := range n {
		out = append(out, prefix+"-"+strconv.Itoa(i))
	}
	return out
}

func TestTwoProcessesWriteDifferentTasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := create(t, dir, "A")
	b := create(t, dir, "B")

	startHelpers(t, dir,
		helperLabels+","+a+",a",
		helperLabels+","+b+",b")

	assertHasLabels(t, dir, a, labelSeries("a", labelWrites))
	assertHasLabels(t, dir, b, labelSeries("b", labelWrites))
	assertLinearChain(t, dir)
}

func TestTwoProcessesWriteTheSameTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := create(t, dir, "A")

	startHelpers(t, dir,
		helperLabels+","+a+",w0",
		helperLabels+","+a+",w1")

	want := append(labelSeries("w0", labelWrites), labelSeries("w1", labelWrites)...)
	assertHasLabels(t, dir, a, want)
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	if got := labelsOf(t, r, a); len(got) != len(want) {
		t.Errorf("task has %d labels, want %d: %v", len(got), len(want), got)
	}
	assertLinearChain(t, dir)
}

func TestTwoProcessesRunningCommandsLoseNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	tasks := map[string]string{"p": create(t, dir, "P"), "q": create(t, dir, "Q")}

	startHelpers(t, dir,
		helperScopes+","+tasks["p"]+",p",
		helperScopes+","+tasks["q"]+",q")

	assertLinearChain(t, dir)
	chain := map[string]bool{}
	for _, c := range strings.Fields(gitOut(t, dir, "rev-list", boardData)) {
		chain[c] = true
	}
	firstParent := map[string]bool{}
	for _, c := range strings.Fields(gitOut(t, dir, "rev-list", "--first-parent", boardData)) {
		firstParent[c] = true
	}
	squashed := 0
	for prefix, id := range tasks {
		var want []string
		for i := range scopeCount {
			want = append(want, scopeLabel(prefix, i, 0), scopeLabel(prefix, i, 1))

			msg := scopeMessage(prefix, i)
			out := gitOut(t, dir, "log", "--all", "--format=%H %P", "--grep=^"+msg+"$")
			if out == "" {
				continue // kept whole: the scope's writes are its own commits
			}
			commits := strings.Split(out, "\n")
			if len(commits) != 1 {
				t.Errorf("%d commits carry %q, want at most 1", len(commits), msg)
				continue
			}
			squashed++
			f := strings.Fields(commits[0])
			if len(f) != 2 || !chain[f[1]] {
				t.Errorf("squash %s of %q has parents %v, want one on the chain", f[0], msg, f[1:])
				continue
			}
			if !firstParent[f[0]] {
				t.Errorf("squash %s of %q is not on the first-parent chain of %s", f[0], msg, boardData)
			}
			// The squash holds this scope's writes and no one else's.
			for _, path := range strings.Split(gitOut(t, dir, "diff-tree", "-r", "--name-only", f[1], f[0]), "\n") {
				if !strings.Contains(path, "/"+id+"/") {
					t.Errorf("squash of %q changes %s, outside task %s", msg, path, id)
				}
			}
		}
		assertHasLabels(t, dir, id, want)
	}
	t.Logf("%d of %d scopes squashed", squashed, 2*scopeCount)
}

// TestHelperWriter is the writer process of the TwoProcesses tests; without
// TASKER_HELPER_WRITER it returns at once.
func TestHelperWriter(t *testing.T) {
	t.Parallel()

	spec := os.Getenv(helperWriterEnv)
	if spec == "" {
		return
	}
	sep := strings.LastIndex(spec, ":")
	if sep < 0 {
		t.Fatalf("%s=%q: want <dir>:<mode>", helperWriterEnv, spec)
	}
	dir := spec[:sep]
	mode := strings.Split(spec[sep+1:], ",")
	if len(mode) != 3 {
		t.Fatalf("%s=%q: want the mode <kind>,<task id>,<prefix>", helperWriterEnv, spec)
	}
	kind, id, prefix := mode[0], mode[1], mode[2]

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer closeRepo(t, r)
	waitForGo(t, dir)

	switch kind {
	case helperLabels:
		for _, l := range labelSeries(prefix, labelWrites) {
			setLabels(t, r, id, l)
		}
	case helperScopes:
		for i := range scopeCount {
			begin(t, r)
			setLabels(t, r, id, scopeLabel(prefix, i, 0))
			setLabels(t, r, id, scopeLabel(prefix, i, 1))
			end(t, r, scopeMessage(prefix, i)+"\n", true)
		}
	default:
		t.Fatalf("unknown helper kind %q", kind)
	}
}

func waitForGo(t *testing.T, dir string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(goFile(dir)); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no go signal from the parent test")
		}
		time.Sleep(helperPoll)
	}
}
