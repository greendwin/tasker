package cli_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/testrepo"
)

// boardSubjects is the subject of every commit of refs/tasker/data, newest
// first.
func boardSubjects(t *testing.T, dir string) []string {
	t.Helper()
	cmd := exec.Command("git", "log", "--format=%s", "refs/tasker/data")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func requireBoard(t *testing.T) {
	t.Helper()
	if !testrepo.BoardStorage() {
		t.Skip("one-commit commands exist on the board storage only")
	}
}

// headerRef is alias/id of the task ref names, as a commit subject spells it.
func headerRef(t *testing.T, dir, ref string) string {
	t.Helper()
	return render.HeaderRef(resolveTask(t, boardOf(t, dir), ref))
}

// requireOneCommit checks that a command that ran since before added exactly
// one commit, with the given subject.
func requireOneCommit(t *testing.T, dir string, before []string, subject string) {
	t.Helper()
	after := boardSubjects(t, dir)
	if len(after) != len(before)+1 {
		t.Fatalf("the command added %d commits, want 1:\n%v", len(after)-len(before), after[:len(after)-len(before)])
	}
	if after[0] != subject {
		t.Errorf("subject = %q, want %q", after[0], subject)
	}
}

func TestDoneWritesOneCommitWithItsSummary(t *testing.T) {
	requireBoard(t)
	dir := testrepo.New(t)
	_, _, first, _ := seedCommandTree(t, dir)

	before := boardSubjects(t, dir)
	mustRun(t, dir, "done", first)
	requireOneCommit(t, dir, before, "tasker: done "+headerRef(t, dir, first))
}

func TestMoveOfTwoTasksIsOneCommit(t *testing.T) {
	requireBoard(t)
	dir := testrepo.New(t)
	story := refOf(t, mustRun(t, dir, "new", "Story"), "created")
	p := refOf(t, mustRun(t, dir, "add", story, "Parent"), "added")
	a := refOf(t, mustRun(t, dir, "add", story, "A"), "added")
	b := refOf(t, mustRun(t, dir, "add", story, "B"), "added")

	before := boardSubjects(t, dir)
	mustRun(t, dir, "move", a, b, "--parent", p)
	want := "tasker: move " + headerRef(t, dir, a) + " " + headerRef(t, dir, b) + " under " + headerRef(t, dir, p)
	requireOneCommit(t, dir, before, want)
}

func TestNewWithEditorIsOneCommit(t *testing.T) {
	requireBoard(t)
	dir := testrepo.New(t)
	cli.StubEditor(t, true, func(_, text string) (string, error) {
		return text + "\nwritten in the editor\n", nil
	})

	mustRun(t, dir, "new", "Seed")
	before := boardSubjects(t, dir)
	out := mustRun(t, dir, "new", "Story", "-e")
	story := refOf(t, out, "created")
	requireOneCommit(t, dir, before, `tasker: new `+headerRef(t, dir, story)+` "Story"`)
	if d := resolveTask(t, boardOf(t, dir), story).Description; !strings.Contains(d, "written in the editor") {
		t.Errorf("Description = %q, want the editor's text", d)
	}
}

func TestOrderWritesOneCommit(t *testing.T) {
	requireBoard(t)
	dir := testrepo.New(t)
	story := refOf(t, mustRun(t, dir, "new", "Story"), "created")
	t1 := refOf(t, mustRun(t, dir, "add", story, "One"), "added")
	t2 := refOf(t, mustRun(t, dir, "add", story, "Two"), "added")
	t3 := refOf(t, mustRun(t, dir, "add", story, "Three"), "added")

	before := boardSubjects(t, dir)
	mustRun(t, dir, "order", t3, t1, t2)
	want := "tasker: order " + headerRef(t, dir, t1) + " " + headerRef(t, dir, t2) + " after " + headerRef(t, dir, t3)
	requireOneCommit(t, dir, before, want)
}

func TestRefusedCommandWritesNoCommit(t *testing.T) {
	requireBoard(t)
	dir := testrepo.New(t)
	story, _, _, _ := seedCommandTree(t, dir)

	before := boardSubjects(t, dir)
	if _, _, code := run(t, dir, "done", story); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if after := boardSubjects(t, dir); len(after) != len(before) {
		t.Errorf("a refused command added commits: %v", after[:len(after)-len(before)])
	}
}

func TestCommandWarningGoesToStderr(t *testing.T) {
	requireBoard(t)
	dir := testrepo.New(t)
	story := refOf(t, mustRun(t, dir, "new", "Story"), "created")

	var wantOut, twinStory string
	{
		// What the command prints with no warning, from a twin repo.
		twin := testrepo.New(t)
		twinStory = refOf(t, mustRun(t, twin, "new", "Story"), "created")
		wantOut = mustRun(t, twin, "start", twinStory)
	}

	cmd := exec.Command("git", "config", "gc.auto", "256")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git config: %v\n%s", err, out)
	}
	d17 := filepath.Join(dir, ".git", "objects", "17")
	if err := os.MkdirAll(d17, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{strings.Repeat("0", 38), strings.Repeat("0", 37) + "1"} {
		if err := os.WriteFile(filepath.Join(d17, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(gitbug.SetGCForTest(func(string) error { return errors.New("boom") }))

	out, errOut, code := run(t, dir, "start", story)
	if code != 0 {
		t.Fatalf("exit %d, want 0\n%s", code, errOut)
	}
	if out != strings.ReplaceAll(wantOut, twinStory, story) {
		t.Errorf("stdout = %q, want %q", out, wantOut)
	}
	lines := strings.Split(strings.TrimSuffix(errOut, "\n"), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "boom") {
		t.Fatalf("stderr = %q, want exactly one line: the gc failure, boom", errOut)
	}
	// The warning already says "tasker:", so it is printed as it is.
	if want := "tasker: collecting loose objects: boom"; lines[0] != want {
		t.Errorf("stderr line = %q, want %q", lines[0], want)
	}
}
