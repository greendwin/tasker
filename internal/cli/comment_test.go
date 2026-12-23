package cli_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestCommentWithMessage(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	before := len(boardSubjects(t, dir))

	out := mustRun(t, dir, "comment", a, "-m", "first")
	if first := strings.Split(out, "\n")[0]; first != "Task "+a+" commented" {
		t.Errorf("headline = %q", first)
	}
	subjects := boardSubjects(t, dir)
	if len(subjects) != before+1 || !strings.HasPrefix(subjects[0], "tasker: comment") {
		t.Errorf("subjects = %q", subjects)
	}
	view := mustRun(t, dir, "view", a)
	i := strings.Index(view, "Comments:")
	if i < 0 || !strings.Contains(view[i:], "first") {
		t.Errorf("view lacks the comment:\n%s", view)
	}
}

func TestCommentOpensEditor(t *testing.T) {
	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")

	var seen string
	cli.StubEditor(t, true, func(_, text string) (string, error) { seen = text; return "from editor", nil })
	mustRun(t, dir, "comment", a)
	if seen != "" {
		t.Errorf("editor opened on %q, want an empty file", seen)
	}
	if view := mustRun(t, dir, "view", a); !strings.Contains(view, "from editor") {
		t.Errorf("view lacks the comment:\n%s", view)
	}

	cli.StubEditor(t, true, func(_, _ string) (string, error) { return "", nil })
	before := len(boardSubjects(t, dir))
	_, stderr, code := run(t, dir, "comment", a)
	if code != 1 || !strings.Contains(stderr, "empty comment") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if got := len(boardSubjects(t, dir)); got != before {
		t.Errorf("commits %d -> %d, want none written", before, got)
	}
}

func TestCommentWithoutMessageNotInteractive(t *testing.T) {
	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	cli.StubEditor(t, false, func(_, _ string) (string, error) {
		t.Error("editor ran")
		return "", nil
	})
	_, stderr, code := run(t, dir, "comment", a)
	if code != 1 || !strings.Contains(stderr, "-m") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}
