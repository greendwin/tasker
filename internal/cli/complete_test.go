package cli_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// The directive lines that keep the shell from offering file names; keepOrder
// also has it list the candidates in tasker's order.
const (
	noFiles   = ":4"
	keepOrder = ":36"
)

// completions asks tasker, as a shell does on Tab, what may stand in place of
// the last argument; it returns the candidates, sorted, and the directive.
func completions(t *testing.T, dir string, args ...string) ([]string, string) {
	t.Helper()
	out := mustRun(t, dir, append([]string{"__complete"}, args...)...)
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	got := lines[:len(lines)-1]
	slices.Sort(got)
	return got, lines[len(lines)-1]
}

// wantCompletions checks the candidates, in any order, and that no file name
// is offered beside them.
func wantCompletions(t *testing.T, dir string, args, want []string) {
	t.Helper()
	want = slices.Sorted(slices.Values(want))
	got, directive := completions(t, dir, args...)
	if !slices.Equal(got, want) {
		t.Errorf("%q offers %q, want %q", args, got, want)
	}
	if directive != noFiles && directive != keepOrder {
		t.Errorf("%q directive = %s, want %s", args, directive, noFiles)
	}
}

func TestCompleteRefs(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "Story A"), "created")
	b := refOf(t, mustRun(t, dir, "add", a, "Task B"), "added")
	c := refOf(t, mustRun(t, dir, "add", a, "Task C"), "added")
	mustRun(t, dir, "done", c)
	rowA, rowB, rowC := a+"\tStory A", b+"\tTask B", c+"\tTask C"
	aID := resolveTask(t, boardOf(t, dir), a).ID
	fullA := a + "/" + aID[:7]

	for _, cmd := range []string{
		"view", "list", "journal", "edit", "comment", "label", "todo", "untodo", "move",
		"order", "start", "review", "done", "cancel", "add", "attach", "files",
	} {
		wantCompletions(t, dir, []string{cmd, ""}, []string{rowA, rowB})
	}
	// Reopening closed tasks is what reset is for.
	for _, cmd := range []string{"reset", "reopen"} {
		wantCompletions(t, dir, []string{cmd, ""}, []string{rowA, rowB, rowC})
	}

	for _, tc := range []struct {
		args, want []string
	}{
		{[]string{"view", b}, []string{rowB}},
		{[]string{"view", "zz"}, nil},
		{[]string{"view", c}, nil}, // closed
		// A slash asks for the id too, as view prints it.
		{[]string{"view", a + "/"}, []string{fullA + "\tStory A"}},
		{[]string{"view", fullA[:len(fullA)-1]}, []string{fullA + "\tStory A"}},
		{[]string{"view", c + "/"}, nil},
		{[]string{"done", fullA, ""}, []string{rowB}},
		// The commands of one ref are done after it.
		{[]string{"view", a, ""}, nil},
		{[]string{"edit", a, ""}, nil},
		{[]string{"comment", a, ""}, nil},
		{[]string{"add", a, ""}, nil},
		// A task named already, however it was named, is not offered again.
		{[]string{"done", a, ""}, []string{rowB}},
		{[]string{"done", aID, ""}, []string{rowB}},
		{[]string{"move", a, "--parent", ""}, []string{rowB}},
		{[]string{"move", a, "-p", ""}, []string{rowB}},
		// The arguments of search are text, even when one looks like a ref.
		{[]string{"search", a, "--parent", ""}, []string{rowA, rowB}},
	} {
		wantCompletions(t, dir, tc.args, tc.want)
	}
}

func TestCompleteCategories(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "feature complete", "bugs")
	a := refOf(t, mustRun(t, dir, "new", "Story A"), "created")

	both := []string{"bugs", "feature complete"}
	for _, args := range [][]string{
		{"new", "--cat", ""},
		{"move", a, "--cat", ""},
		{"search", "--cat", ""},
		{"cat", "rename", ""},
		{"cat", "rm", ""},
	} {
		wantCompletions(t, dir, args, both)
	}
	wantCompletions(t, dir, []string{"new", "--cat", "fe"}, []string{"feature complete"})
	wantCompletions(t, dir, []string{"cat", "rename", "bugs", ""}, nil)
	wantCompletions(t, dir, []string{"cat", "rm", "bugs", ""}, nil)
}

// A category may stand in place of a task for some commands: Tab offers the
// categories after the tasks, and order does not mix the two.
func TestCompleteTasksAndCategories(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "feature complete", "bugs", "zebra")
	a := refOf(t, mustRun(t, dir, "new", "Story A"), "created")
	b := refOf(t, mustRun(t, dir, "new", "Story B"), "created")
	rowA, rowB := a+"\tStory A", b+"\tStory B"
	const complete, bugs, zebra = "feature complete", "bugs", "zebra"

	// Tasks first.
	rows := []string{rowA, rowB}
	slices.Sort(rows)
	want := strings.Join(append(rows, complete, bugs, zebra, keepOrder), "\n") + "\n"
	if got := mustRun(t, dir, "__complete", "add", ""); got != want {
		t.Errorf("add offers\n%s, want\n%s", got, want)
	}

	for _, tc := range []struct {
		args, want []string
	}{
		{[]string{"order", ""}, []string{rowA, rowB, complete, bugs, zebra}},
		{[]string{"order", "--front", ""}, []string{rowA, rowB, complete, bugs, zebra}},
		{[]string{"order", "zebra", ""}, []string{complete, bugs}},
		{[]string{"order", "zebra", "bugs", ""}, []string{complete}},
		{[]string{"move", a, "--parent", ""}, []string{rowB, complete, bugs, zebra}},
		{[]string{"add", "fe"}, []string{complete}},
	} {
		got, directive := completions(t, dir, tc.args...)
		if want := slices.Sorted(slices.Values(tc.want)); !slices.Equal(got, want) || directive != keepOrder {
			t.Errorf("%q offers %q %s, want %q", tc.args, got, directive, want)
		}
	}
	wantCompletions(t, dir, []string{"order", a, ""}, []string{rowB})
	wantCompletions(t, dir, []string{"add", "bugs", ""}, nil)
	wantCompletions(t, dir, []string{"search", "--parent", ""}, []string{rowA, rowB})
}

func TestCompleteNames(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "Story A"), "created")
	b := refOf(t, mustRun(t, dir, "new", "Story B"), "created")
	mustRun(t, dir, "label", a, "--add", "plan")
	mustRun(t, dir, "label", b, "--add", "spec,plan")
	mustRun(t, dir, "done", b)

	for _, tc := range []struct {
		args, want []string
	}{
		{[]string{"search", "--status", ""}, []string{"pending", "in-progress", "in-review", "done", "cancelled"}},
		{[]string{"search", "--status", "in-"}, []string{"in-progress", "in-review"}},
		{[]string{"search", "--status", "done,in-r"}, []string{"done,in-review"}},
		{[]string{"search", "--status", "done,d"}, nil},
		{[]string{"label", a, "--add", ""}, []string{"plan", "spec"}},
		{[]string{"label", a, "--remove", ""}, []string{"plan", "spec"}},
		{[]string{"label", a, "--add", "plan,"}, []string{"plan,spec"}},
		{[]string{"search", "--label", ""}, []string{"plan", "spec"}},
		{[]string{"search", "--label", "plan,"}, nil}, // one label, not a list
		{[]string{"list", "--color", ""}, []string{"auto", "always", "never"}},
	} {
		wantCompletions(t, dir, tc.args, tc.want)
	}
}

// Where tasker expects a text of the user's own, Tab offers nothing, file
// names included.
func TestCompleteNoFiles(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "Story A"), "created")
	for _, args := range [][]string{
		{"new", ""},
		{"add", a, ""},
		{"edit", a, "--title", ""},
		{"search", ""},
		{"sync", "--remote", ""},
		{"todo", a, "--scope", ""},
	} {
		wantCompletions(t, dir, args, nil)
	}
}

func TestCompleteFiles(t *testing.T) {
	t.Parallel()

	dir, a := withFiles(t, "shot.png", "", "b\x1b c.png")
	closed := refOf(t, mustRun(t, dir, "new", "B"), "created")
	mustRun(t, dir, "done", closed)
	one, two, three := "1\tshot.png", "2", "3\tb c.png"
	for _, tc := range []struct {
		args, want []string
	}{
		{[]string{"files", ""}, []string{a + "\tA"}},
		{[]string{"files", a, ""}, []string{one, two, three}},
		{[]string{"files", a, "3"}, []string{three}},
		{[]string{"files", a, "1", ""}, []string{two, three}},
		{[]string{"files", a, "--remove", ""}, []string{one, two, three}},
		{[]string{"files", a, "1", "--rename", ""}, nil},
		{[]string{"files", "zz", ""}, nil},
		{[]string{"attach", a, "--replace", ""}, []string{one, two, three}},
		{[]string{"attach", a, "--name", ""}, nil},
	} {
		wantCompletions(t, dir, tc.args, tc.want)
	}

	// Here a path may stand, so the shell offers file names.
	const files = ":0"
	for _, tc := range []struct {
		args, want []string
	}{
		{[]string{"attach", a, ""}, nil},
		{[]string{"attach", a, "shot.png", ""}, nil},
		{[]string{"attach", a, "shot.png", "log.txt", ""}, nil},
		{[]string{"files", a, "--save", ""}, []string{one, two, three}},
		{[]string{"files", a, "--save="}, nil},
	} {
		got, directive := completions(t, dir, tc.args...)
		if !slices.Equal(got, tc.want) || directive != files {
			t.Errorf("%q offers %q %s, want %q %s", tc.args, got, directive, tc.want, files)
		}
	}
}

// boardTip is the commit the board of dir is at, or "" without a board.
func boardTip(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "for-each-ref", "--format=%(objectname)", "refs/tasker/data")
	cmd.Dir = dir
	out, _ := cmd.Output() // fails outside a repository
	return strings.TrimSpace(string(out))
}

// Whatever is wrong with the board, Tab offers what can be read and leaves
// the prompt alone.
func TestCompleteIsQuiet(t *testing.T) {
	t.Parallel()

	quiet := func(name, dir string, want []string) {
		t.Helper()
		before := boardTip(t, dir)
		wantCompletions(t, dir, []string{"view", ""}, want)
		_, errOut, _ := run(t, dir, "__complete", "view", "")
		if strings.Contains(errOut, "warning") || strings.Contains(errOut, "tasker:") {
			t.Errorf("%s: stderr = %q", name, errOut)
		}
		if after := boardTip(t, dir); after != before {
			t.Errorf("%s: completion moved the board from %q to %q", name, before, after)
		}
	}

	quiet("no repository", t.TempDir(), nil)

	newer, _, k := newerRepo(t)
	if boardTip(t, newer) == "" {
		t.Fatal("no board to compare")
	}
	quiet("newer task", newer, []string{k + "\tTask K"})

	damaged := testrepo.New(t)
	a := refOf(t, mustRun(t, damaged, "new", "Story A"), "created")
	b := refOf(t, mustRun(t, damaged, "new", "Story B"), "created")
	testrepo.Damage(t, damaged, resolveTask(t, boardOf(t, damaged), a).ID)
	quiet("damaged task", damaged, []string{b + "\tStory B"})
}
