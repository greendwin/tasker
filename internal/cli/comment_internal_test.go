package cli

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

func TestCommentFromStdin(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	out, errOut, code := runWithStdin(dir, "", "new", "A")
	if code != 0 {
		t.Fatalf("new: %d %s", code, errOut)
	}
	ref := strings.Fields(strings.Split(out, "\n")[0])[1]

	out, errOut, code = runWithStdin(dir, "from stdin\n", "comment", ref, "-m", "-")
	if code != 0 {
		t.Fatalf("comment: %d %s", code, errOut)
	}
	if !strings.HasPrefix(out, "Task "+ref+" commented") {
		t.Errorf("out = %q", out)
	}
	view, _, _ := runWithStdin(dir, "", "view", ref)
	if !strings.Contains(view, "from stdin") {
		t.Errorf("view lacks the comment:\n%s", view)
	}
}

func TestCommentFromEmptyStdinWritesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	out, _, _ := runWithStdin(dir, "", "new", "A")
	ref := strings.Fields(strings.Split(out, "\n")[0])[1]
	tip := gitIn(t, dir, "", "rev-parse", "refs/tasker/data")

	_, errOut, code := runWithStdin(dir, " \n", "comment", ref, "-m", "-")
	if code != 1 || !strings.Contains(errOut, "empty comment") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	if got := gitIn(t, dir, "", "rev-parse", "refs/tasker/data"); got != tip {
		t.Errorf("board moved: %s -> %s", tip, got)
	}
}
