package cli_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

func TestTodoAddsLabel(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	out := mustRun(t, dir, "todo", a)
	if !strings.HasPrefix(out, "Task "+a+" marked todo\n") {
		t.Errorf("out = %q", out)
	}
	if got := labelsOf(t, dir, a); !slices.Equal(got, []string{"todo"}) {
		t.Errorf("labels = %v", got)
	}
	if !strings.HasPrefix(boardSubjects(t, dir)[0], "tasker: todo") {
		t.Errorf("subject = %q", boardSubjects(t, dir)[0])
	}
	if out := mustRun(t, dir, "todo", a); !strings.HasPrefix(out, "Task "+a+" already todo\n") {
		t.Errorf("repeat out = %q", out)
	}
	mustRun(t, dir, "todo", a, "--scope", "ui")
	if got := labelsOf(t, dir, a); !slices.Equal(got, []string{"todo", "todo/ui"}) {
		t.Errorf("labels = %v", got)
	}
}

// d8: a task marked in any scope is todo already, as for the TUI's t.
func TestTodoLeavesAScopedMarkAlone(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	b := refOf(t, mustRun(t, dir, "new", "B"), "created")
	mustRun(t, dir, "todo", a, "--scope", "ui")
	commits := len(boardSubjects(t, dir))
	if out := mustRun(t, dir, "todo", a); !strings.HasPrefix(out, "Task "+a+" already todo\n") {
		t.Errorf("out = %q", out)
	}
	if n := len(boardSubjects(t, dir)); n != commits {
		t.Errorf("%d commits made, want none", n-commits)
	}
	mustRun(t, dir, "todo", a, b)
	mustRun(t, dir, "todo", a, "--scope", "cli")
	if got := labelsOf(t, dir, a); !slices.Equal(got, []string{"todo/cli", "todo/ui"}) {
		t.Errorf("a labels = %v", got)
	}
	if got := labelsOf(t, dir, b); !slices.Equal(got, []string{"todo"}) {
		t.Errorf("b labels = %v", got)
	}
}

func TestTodoBadScopeRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	_, stderr, code := run(t, dir, "todo", a, "--scope", "a b")
	if code != 1 || !strings.HasPrefix(stderr, "tasker:") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestUntodoRemovesEveryScope(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	b := refOf(t, mustRun(t, dir, "new", "B"), "created")
	mustRun(t, dir, "label", a, "--add", "todo/a,todo/b,keep")
	mustRun(t, dir, "label", b, "--add", "todo,todo/x")
	out := mustRun(t, dir, "untodo", a, b)
	treeOnly(t, out, 2)
	if got := labelsOf(t, dir, a); !slices.Equal(got, []string{"keep"}) {
		t.Errorf("a labels = %v", got)
	}
	if got := labelsOf(t, dir, b); len(got) != 0 {
		t.Errorf("b labels = %v", got)
	}

	mustRun(t, dir, "label", a, "--add", "todo/a,todo/b")
	mustRun(t, dir, "untodo", a, "--scope", "a")
	if got := labelsOf(t, dir, a); !slices.Equal(got, []string{"keep", "todo/b"}) {
		t.Errorf("after scoped untodo labels = %v", got)
	}
	if out := mustRun(t, dir, "untodo", b); !strings.Contains(out, "Task "+b+" not todo") {
		t.Errorf("out = %q", out)
	}
}

func todoSeed(t *testing.T) (dir, s1, s2, s3, c1, c2 string) {
	t.Helper()
	dir = testrepo.New(t)
	s1 = refOf(t, mustRun(t, dir, "new", "Story one"), "created")
	s2 = refOf(t, mustRun(t, dir, "new", "Story two"), "created")
	s3 = refOf(t, mustRun(t, dir, "new", "Story three"), "created")
	c1 = refOf(t, mustRun(t, dir, "add", s1, "Child one"), "added")
	c2 = refOf(t, mustRun(t, dir, "add", s1, "Child two"), "added")
	return
}

func TestListTodo(t *testing.T) {
	t.Parallel()

	dir, _, s2, _, c1, _ := todoSeed(t)
	mustRun(t, dir, "todo", c1, s2)
	out := mustRun(t, dir, "list", "--todo")
	for _, want := range []string{"Story one", "Child one", "Story two"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"Story three", "Child two"} {
		if strings.Contains(out, not) {
			t.Errorf("unexpected %q:\n%s", not, out)
		}
	}
}

// A closed task still marked todo is listed only with --all.
func TestListTodoClosed(t *testing.T) {
	t.Parallel()

	dir, _, s2, _, c1, _ := todoSeed(t)
	mustRun(t, dir, "todo", c1, s2)
	mustRun(t, dir, "done", s2)
	if out := mustRun(t, dir, "list", "--todo"); strings.Contains(out, "Story two") || !strings.Contains(out, "Child one") {
		t.Errorf("--todo:\n%s", out)
	}
	if out := mustRun(t, dir, "list", "--todo", "--all"); !strings.Contains(out, "Story two") || !strings.Contains(out, "Child one") {
		t.Errorf("--todo --all:\n%s", out)
	}
}

func TestListTodoScope(t *testing.T) {
	t.Parallel()

	dir, _, _, _, c1, c2 := todoSeed(t)
	mustRun(t, dir, "todo", c1, "--scope", "ui")
	mustRun(t, dir, "todo", c2)
	out := mustRun(t, dir, "list", "--todo=ui")
	if !strings.Contains(out, "Child one") || strings.Contains(out, "Child two") {
		t.Errorf("out:\n%s", out)
	}
	all := mustRun(t, dir, "list", "--todo")
	if !strings.Contains(all, "Child one") || !strings.Contains(all, "Child two") {
		t.Errorf("all:\n%s", all)
	}
}

func TestListTodoWithRefsOrRevRefused(t *testing.T) {
	t.Parallel()

	dir, s1, _, _, _, _ := todoSeed(t)
	for _, args := range [][]string{{"list", s1, "--todo"}, {"list", "--rev", "--todo"}} {
		_, stderr, code := run(t, dir, args...)
		if code != 1 || !strings.HasPrefix(stderr, "tasker: give only one of <ref>..., --rev and --todo\n") {
			t.Errorf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
}

func TestListTodoEmpty(t *testing.T) {
	t.Parallel()

	dir, _, _, _, _, _ := todoSeed(t)
	if out := mustRun(t, dir, "list", "--todo"); out != "No tasks to show.\n" {
		t.Errorf("out = %q", out)
	}
}

// "all" is reserved for every scope: neither todo nor untodo takes it.
func TestTodoScopeAllRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	for _, verb := range []string{"todo", "untodo"} {
		_, stderr, code := run(t, dir, verb, a, "--scope", "all")
		if code != 1 || !strings.Contains(stderr, `the scope "all" is reserved`) {
			t.Errorf("%s: exit %d, stderr %q", verb, code, stderr)
		}
	}
}

func TestListHelpShowsTodoAll(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	out := mustRun(t, dir, "list", "--help")
	if !strings.Contains(out, "--todo scope[=all]") || !strings.Contains(out, "--todo --all") {
		t.Errorf("help:\n%s", out)
	}
}

// --todo=all is a bare --todo: every scope.
func TestListTodoAllIsEveryScope(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "Plain"), "created")
	b := refOf(t, mustRun(t, dir, "new", "Scoped"), "created")
	mustRun(t, dir, "todo", a)
	mustRun(t, dir, "todo", b, "--scope", "ui")
	for _, args := range [][]string{{"list", "--todo"}, {"list", "--todo=all"}} {
		out := mustRun(t, dir, args...)
		if !strings.Contains(out, "Plain") || !strings.Contains(out, "Scoped") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
}
