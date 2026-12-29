package cli_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func labelsOf(t *testing.T, dir, ref string) []string {
	t.Helper()
	return resolveTask(t, boardOf(t, dir), ref).Labels
}

func TestLabelAddRemove(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	b := refOf(t, mustRun(t, dir, "new", "B"), "created")
	mustRun(t, dir, "label", a, "--add", "x")
	before := len(boardSubjects(t, dir))

	out := mustRun(t, dir, "label", a, b, "--add", "spec,plan", "--remove", "x")
	treeOnly(t, out, 2)
	for _, ref := range []string{a, b} {
		if got := labelsOf(t, dir, ref); !slices.Equal(got, []string{"plan", "spec"}) {
			t.Errorf("%s labels = %v, want [plan spec]", ref, got)
		}
	}
	subjects := boardSubjects(t, dir)
	if len(subjects) != before+1 {
		t.Fatalf("commits = %d, want %d", len(subjects), before+1)
	}
	if !strings.HasPrefix(subjects[0], "tasker: label") {
		t.Errorf("subject = %q", subjects[0])
	}
}

func TestLabelWithoutFlagsRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	_, stderr, code := run(t, dir, "label", a)
	if code != 1 {
		t.Errorf("exit = %d, want 1", code)
	}
	if !strings.Contains(stderr, "--add") || !strings.Contains(stderr, "--remove") {
		t.Errorf("stderr = %q, want it to name --add and --remove", stderr)
	}
}

func TestLabelAlreadyUpToDate(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	mustRun(t, dir, "label", a, "--add", "spec")
	before := len(boardSubjects(t, dir))

	out := mustRun(t, dir, "label", a, "--add", "spec")
	if first, _, _ := strings.Cut(out, "\n"); first != "Task "+a+" labels already up to date" {
		t.Errorf("headline = %q", first)
	}
	if strings.Contains(out, "<<<") {
		t.Errorf("row highlighted:\n%s", out)
	}
	if n := len(boardSubjects(t, dir)); n != before {
		t.Errorf("commits = %d, want %d", n, before)
	}
}

func TestLabelRefusesBadLabelBeforeAnyWrite(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	b := refOf(t, mustRun(t, dir, "new", "B"), "created")
	before := len(boardSubjects(t, dir))

	_, _, code := run(t, dir, "label", a, b, "--add", "ok,bad label")
	if code != 1 {
		t.Errorf("exit = %d, want 1", code)
	}
	for _, ref := range []string{a, b} {
		if got := labelsOf(t, dir, ref); len(got) != 0 {
			t.Errorf("%s labels = %v, want none", ref, got)
		}
	}
	if n := len(boardSubjects(t, dir)); n != before {
		t.Errorf("commits = %d, want %d", n, before)
	}
	if _, _, code := run(t, dir, "label", a, "--add", "a,,b"); code != 1 {
		t.Errorf("a,,b exit = %d, want 1", code)
	}
}

func TestLabelNamingATaskTwiceReportsItOnce(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")

	before := len(boardSubjects(t, dir))
	out := mustRun(t, dir, "label", a, a, "--add", "x,x")
	if got := len(boardSubjects(t, dir)); got != before+1 {
		t.Errorf("commits = %d, want %d", got, before+1)
	}
	if got := labelsOf(t, dir, a); !slices.Equal(got, []string{"x"}) {
		t.Errorf("labels = %v, want [x]", got)
	}
	if n := strings.Count(out, "Task "+a+" "); n != 1 {
		t.Errorf("headlines for %s = %d, want 1:\n%s", a, n, out)
	}
	if !strings.HasPrefix(out, "Task "+a+" labelled\n") {
		t.Errorf("output = %q", out)
	}
}

func TestLabelRemovesAnExistingTodoAll(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	all := task.TodoScope(task.TodoAll)
	ticket := gitbugtest.Ticket(t, dir, "Imported", "")
	gitbugtest.Label(t, dir, ticket, all)
	mustRun(t, dir, "upgrade", "--copy")
	if got := labelsOf(t, dir, ticket); !slices.Contains(got, all) {
		t.Fatalf("labels = %v, want %s from the import", got, all)
	}

	mustRun(t, dir, "label", ticket, "--remove", all)
	if got := labelsOf(t, dir, ticket); slices.Contains(got, all) {
		t.Errorf("labels = %v, still has %s", got, all)
	}
}

// An import can bring a label with a comma, which tasker itself never adds:
// --remove takes it whole when a named task has it, and splits otherwise.
func TestLabelRemovesALabelWithAComma(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ticket := gitbugtest.Ticket(t, dir, "Imported", "")
	gitbugtest.Label(t, dir, ticket, "a,b", "a", "b", "c")
	mustRun(t, dir, "upgrade", "--copy")
	if got := labelsOf(t, dir, ticket); !slices.Contains(got, "a,b") {
		t.Fatalf("labels = %v, want a,b from the import", got)
	}

	mustRun(t, dir, "label", ticket, "--remove", "a,b", "--remove", "c")
	if got, want := labelsOf(t, dir, ticket), []string{"a", "b"}; !slices.Equal(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
	mustRun(t, dir, "label", ticket, "--remove", "a,b")
	if got := labelsOf(t, dir, ticket); len(got) != 0 {
		t.Errorf("labels = %v, want none", got)
	}
}
