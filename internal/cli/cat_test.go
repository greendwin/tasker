package cli_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// catLines is `cat list` split into lines.
func catLines(t *testing.T, dir string) []string {
	t.Helper()
	return strings.Split(strings.TrimSuffix(mustRun(t, dir, "cat", "list"), "\n"), "\n")
}

func hasHeader(lines []string, cat string) bool {
	for _, line := range lines {
		if name, _, _ := strings.Cut(line, " "); name == cat {
			return true
		}
	}
	return false
}

func TestCatNewListRenameRemove(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	if got := mustRun(t, dir, "cat", "list"); got != "No categories.\n" {
		t.Errorf("empty cat list = %q", got)
	}

	if got := mustRun(t, dir, "cat", "new", "Bugs"); got != "Category Bugs created\n" {
		t.Errorf("cat new = %q", got)
	}
	mustRun(t, dir, "cat", "new", "Features")

	story := refOf(t, mustRun(t, dir, "new", "Fix it", "--cat", "bugs"), "created")
	mustRun(t, dir, "new", "Fix more", "--cat", "bugs")
	mustRun(t, dir, "done", story)

	lines := catLines(t, dir)
	if len(lines) != 2 {
		t.Fatalf("cat list has %d lines, want 2: %q", len(lines), lines)
	}
	if !strings.HasPrefix(lines[0], "Bugs ") || !strings.HasSuffix(lines[0], "1 open / 2 stories") {
		t.Errorf("first line = %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "Features ") || !strings.HasSuffix(lines[1], "0 open / 0 stories") {
		t.Errorf("second line = %q", lines[1])
	}
	if strings.Index(lines[0], "1 open") != strings.Index(lines[1], "0 open") {
		t.Errorf("annotations are not in one column: %q", lines)
	}

	if got := mustRun(t, dir, "cat", "rename", "feat", "Ideas"); got != "Category Features renamed to Ideas\n" {
		t.Errorf("cat rename = %q", got)
	}
	if got := mustRun(t, dir, "cat", "rm", "ideas"); got != "Category Ideas removed\n" {
		t.Errorf("cat rm = %q", got)
	}
	if lines := catLines(t, dir); len(lines) != 1 || !strings.HasPrefix(lines[0], "Bugs") {
		t.Errorf("cat list after rm = %q", lines)
	}
}

func TestCatRmInUseRefuses(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "Bugs")
	mustRun(t, dir, "new", "Fix it", "--cat", "bugs")

	out, errOut, code := run(t, dir, "cat", "rm", "bugs")
	if code == 0 || out != "" {
		t.Errorf("exit %d, stdout %q; want failure", code, out)
	}
	if !strings.Contains(errOut, "still has 1 story") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestCatBareHelpAndOldFormRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	out := mustRun(t, dir, "cat")
	for _, w := range []string{"new", "rename", "rm", "list"} {
		if !strings.Contains(out, w) {
			t.Errorf("cat help lacks %q:\n%s", w, out)
		}
	}

	_, errOut, code := run(t, dir, "cat", "a1", "backend")
	if code == 0 || !strings.Contains(errOut, "unknown command") {
		t.Errorf("old form: exit %d, stderr %q", code, errOut)
	}
}

func TestNewCatUnknownRefuses(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	_, errOut, code := run(t, dir, "new", "x", "--cat", "nope")
	if code == 0 || !strings.Contains(errOut, `no category "nope" (create it with: tasker cat new <name>)`) {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestAddToCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "Features")

	out := mustRun(t, dir, "add", "feat", "x")
	if !strings.HasPrefix(out, "Task ") || !hasHeader(strings.Split(out, "\n"), "Features") {
		t.Errorf("add output lacks Features header:\n%s", out)
	}
	b := boardOf(t, dir)
	if len(b.Categories) != 1 || len(b.StoriesIn(b.Categories[0].ID)) != 1 {
		t.Errorf("the story is not in the category")
	}
}

func TestMoveCatSeveralRefs(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "Features")
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	b := refOf(t, mustRun(t, dir, "new", "B"), "created")

	out := mustRun(t, dir, "move", a, b, "--cat", "feat")
	treeOnly(t, out, 2)
	c := refOf(t, mustRun(t, dir, "new", "C"), "created")
	out = mustRun(t, dir, "move", a, c, "--cat", "feat")
	if !strings.HasPrefix(out, "Task "+a+" was already there\n\n") || strings.Count(out, "Task ") != 1 {
		t.Errorf("want a line for %s only:\n%s", a, out)
	}
	board := boardOf(t, dir)
	if n := len(board.StoriesIn(board.Categories[0].ID)); n != 3 {
		t.Errorf("category holds %d stories, want 3", n)
	}
}

func TestMoveCatValidatesBeforeWriting(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "Features")
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")

	if _, _, code := run(t, dir, "move", a, "zzz", "--cat", "feat"); code == 0 {
		t.Fatal("want failure")
	}
	if _, _, code := run(t, dir, "move", a, "--cat", "nope"); code == 0 {
		t.Fatal("want failure")
	}
	board := boardOf(t, dir)
	if n := len(board.StoriesIn(board.Categories[0].ID)); n != 0 {
		t.Errorf("a refused move wrote %d stories", n)
	}
}

func TestMoveNoCat(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "Features")
	a := refOf(t, mustRun(t, dir, "new", "A", "--cat", "feat"), "created")

	out := mustRun(t, dir, "move", a, "--no-cat")
	if !strings.HasPrefix(out, "Task "+a+" moved out of its category\n") {
		t.Errorf("output:\n%s", out)
	}
	if got := resolveTask(t, boardOf(t, dir), a).CatID; got != "" {
		t.Errorf("CatID = %q", got)
	}
	out = mustRun(t, dir, "move", a, "--no-cat")
	if !strings.HasPrefix(out, "Task "+a+" was already there\n") || strings.Contains(out, "<<<") {
		t.Errorf("second run:\n%s", out)
	}
}

func TestMoveFlagsExclusive(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "Features")
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")

	for _, args := range [][]string{
		{"move", a},
		{"move", a, "--root", "--no-cat"},
		{"move", a, "--cat", "feat", "--no-cat"},
		{"move", a, "--cat", "feat", "--parent", a},
	} {
		_, errOut, code := run(t, dir, args...)
		want := "tasker: give exactly one of --parent, --root, --cat, --no-cat or --delete"
		if code == 0 || !strings.Contains(errOut, want) {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

func TestOrderCategories(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "Bugs", "Features", "Docs")

	out := mustRun(t, dir, "order", "bugs", "docs")
	if !strings.HasPrefix(out, "Categories reordered\n") {
		t.Errorf("output:\n%s", out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")[1:]
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "Bugs") || !strings.HasPrefix(lines[1], "Docs") || !strings.HasPrefix(lines[2], "Features") {
		t.Errorf("order = %q", lines)
	}

	mustRun(t, dir, "order", "--front", "features")
	if l := catLines(t, dir); !strings.HasPrefix(l[0], "Features") {
		t.Errorf("after --front: %q", l)
	}
}

func TestOrderMixRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "Bugs", "Features")
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")

	for _, args := range [][]string{
		{"order", "bugs", "features", a},
		{"order", "--front", "features", a},
	} {
		_, errOut, code := run(t, dir, args...)
		if code == 0 || !strings.Contains(errOut, "tasker: order takes tasks or categories, not both") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
	if l := catLines(t, dir); !strings.HasPrefix(l[0], "Bugs") {
		t.Errorf("a refused order wrote: %q", l)
	}
}

// A task first and a category later is the same refusal as the other way
// round, not "no task matching".
func TestOrderMixWithTaskFirstRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "Bugs", "Features")
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	b := refOf(t, mustRun(t, dir, "new", "B"), "created")

	for _, args := range [][]string{
		{"order", a, "bugs"},
		{"order", a, b, "bugs"},
		{"order", "--front", a, "bugs"},
	} {
		_, errOut, code := run(t, dir, args...)
		if code == 0 || !strings.Contains(errOut, "tasker: order takes tasks or categories, not both") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}
