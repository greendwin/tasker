package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestNewCreatesRootStoryWithAliasAndOrder(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedCategories(t, dir, "backend")

	out := mustRun(t, dir, "new", "Build authentication", "--cat", "backend", "--desc", "JWT, RS256.")
	alias := refOf(t, out, "created")
	if !task.IsAlias(alias) {
		t.Errorf("ref %q is not an alias", alias)
	}

	b := boardOf(t, dir)
	if len(b.Roots) != 1 {
		t.Fatalf("Roots = %d, want 1", len(b.Roots))
	}
	root := b.Roots[0]
	if root.Alias != alias {
		t.Errorf("Alias = %q, want the ref the command printed, %q", root.Alias, alias)
	}
	if root.Title != "Build authentication" {
		t.Errorf("Title = %q", root.Title)
	}
	if c := b.CategoryByID[root.CatID]; c == nil || c.Name != "backend" {
		t.Errorf("category = %v, want backend", c)
	}
	if root.Description != "JWT, RS256." {
		t.Errorf("Description = %q", root.Description)
	}
	if root.Status != task.StatusPending {
		t.Errorf("Status = %v, want pending", root.Status)
	}
	if root.Ord == "" {
		t.Error("Ord is empty, want an order key")
	}

	// The headline is followed by the context tree, which is where the title
	// is printed.
	if !strings.Contains(out, "backend") || !strings.Contains(out, "Build authentication") {
		t.Errorf("output does not show the new story in its category:\n%s", out)
	}
}

func TestAddCreatesChildrenInOrder(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	first := refOf(t, mustRun(t, dir, "add", story, "Design login flow"), "added")
	second := refOf(t, mustRun(t, dir, "add", story, "Implement JWT tokens"), "added")

	listed := mustRun(t, dir, "list", "--all")
	if i, j := strings.Index(listed, "Design login flow"), strings.Index(listed, "Implement JWT tokens"); i < 0 || j < 0 || i > j {
		t.Errorf("children are not listed in creation order:\n%s", listed)
	}

	b := boardOf(t, dir)
	parent := resolveTask(t, b, story)
	kids := b.Children[parent.ID]
	if len(kids) != 2 {
		t.Fatalf("children = %d, want 2", len(kids))
	}
	if kids[0].Ord >= kids[1].Ord {
		t.Errorf("order keys %q and %q do not increase", kids[0].Ord, kids[1].Ord)
	}

	for _, ref := range []string{first, second} {
		if !task.IsAlias(ref) {
			t.Errorf("ref %q is not an alias", ref)
		}
	}
	if story == first || story == second || first == second {
		t.Errorf("aliases %q, %q and %q are not all distinct", story, first, second)
	}
}

// i5: a fourth level nests like any other, and its ref looks like any other.
func TestAddNestsAFourthLevel(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	task2 := refOf(t, mustRun(t, dir, "add", story, "Implement JWT tokens"), "added")
	subtask := refOf(t, mustRun(t, dir, "add", task2, "RS256 signing"), "added")

	out := mustRun(t, dir, "add", subtask, "Pick a key size")
	deep := refOf(t, out, "added")

	if !strings.Contains(out, "\n      "+deep+": Pick a key size") {
		t.Errorf("the new row is not nested one level below the subtask:\n%s", out)
	}
	colored := mustRun(t, dir, "list", "--color=always")
	st := render.NewStyles(true)
	if !strings.Contains(colored, st.Ref(deep[:1])+st.RefDigit(deep[1:])) {
		t.Errorf("the fourth-level ref is not two-tone:\n%q", colored)
	}
}

func TestNewRejectsEmptyAndMultilineTitle(t *testing.T) {
	t.Parallel()

	for name, title := range map[string]string{"empty": "  ", "multiline": "a\nb"} {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)

			out, errOut, code := run(t, dir, "new", title)
			if code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
			if !strings.Contains(errOut, "title") {
				t.Errorf("stderr = %q, want a message naming the title", errOut)
			}
			if n := len(boardOf(t, dir).Tasks); n != 0 {
				t.Errorf("the repository holds %d tasks, want none", n)
			}
		})
	}
}

// A --cat value must name an existing category: a typo no longer creates one,
// and a value that is no category (a reserved "t:" label, a control character)
// is refused the same way, with nothing written.
func TestNewRejectsAnUnknownCategory(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"typo":              "backnd",
		"control character": "back\x1b[31mend",
		"reserved prefix":   "t:status:done",
	}

	for name, cat := range cases {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)

			out, errOut, code := run(t, dir, "new", "Build authentication", "--cat", cat)
			if code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
			if !strings.Contains(errOut, "no category") {
				t.Errorf("stderr = %q, want the unknown-category refusal", errOut)
			}
			if n := len(boardOf(t, dir).Tasks); n != 0 {
				t.Errorf("the repository holds %d tasks, want none", n)
			}
		})
	}
}

func TestAddPrintsTheContextTreeWithTheNewTaskMarked(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	out := mustRun(t, dir, "add", story, "Session storage")

	child := refOf(t, out, "added")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if lines[0] != "Task "+child+" added" {
		t.Errorf("first line = %q, want the headline", lines[0])
	}
	if n := strings.Count(out, "<<<"); n != 1 {
		t.Errorf("output carries %d highlights, want 1:\n%s", n, out)
	}
	for _, line := range lines {
		if strings.Contains(line, "<<<") && !strings.Contains(line, "Session storage") {
			t.Errorf("the highlight is on %q, want it on the new task's row", line)
		}
	}
	// The parent is the context the new task is read in.
	if !strings.Contains(out, "Build authentication") {
		t.Errorf("output does not show the parent story:\n%s", out)
	}
}

func TestAddWithUnknownParentFails(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	out, errOut, code := run(t, dir, "add", "zz9", "Session storage")
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if want := "tasker: no task matching \"zz9\"\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
}

// run executes one tasker invocation and returns its stdout, stderr and exit
// status.
func run(t *testing.T, dir string, args ...string) (string, string, int) {
	t.Helper()

	var out, errBuf bytes.Buffer
	code := cli.Run(args, &out, &errBuf, dir)
	return out.String(), errBuf.String(), code
}

// mustRun is run for a command that is expected to succeed, returning its
// stdout.
func mustRun(t *testing.T, dir string, args ...string) string {
	t.Helper()

	out, errOut, code := run(t, dir, args...)
	if code != 0 {
		t.Fatalf("tasker %v: exit %d\n%s", args, code, errOut)
	}
	return out
}

// refOf reads the ref out of a headline, "Task ab1 created", failing the test
// when the output does not open with one carrying the expected verb.
func refOf(t *testing.T, out, verb string) string {
	t.Helper()

	line, _, _ := strings.Cut(out, "\n")
	fields := strings.Fields(line)
	if len(fields) != 3 || fields[0] != "Task" || fields[2] != verb {
		t.Fatalf("first line = %q, want %q", line, "Task <ref> "+verb)
	}
	return fields[1]
}

// boardOf reads the repository back, the way a second tasker run would.
// seedCategories creates the named categories through the app.
func seedCategories(t *testing.T, dir string, names ...string) {
	t.Helper()

	a, err := app.Open(dir)
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	for _, n := range names {
		if _, err := a.NewCategory(n); err != nil {
			t.Fatalf("NewCategory(%q): %v", n, err)
		}
	}
}

func boardOf(t *testing.T, dir string) *task.Board {
	t.Helper()

	a, err := app.Open(dir)
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	return a.Board()
}

func resolveTask(t *testing.T, b *task.Board, ref string) *task.Task {
	t.Helper()

	tk, err := b.Resolve(ref)
	if err != nil {
		t.Fatalf("Resolve(%q): %v", ref, err)
	}
	return tk
}

// A category name may hold a slash, and the part after it may happen to be an
// id prefix. The alias/id form must not capture it: "ops/<hex>" is not
// alias-shaped before the slash, so add files the task in the category.
func TestAddToACategoryWhoseNameLooksLikeAliasSlashID(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	mustRun(t, dir, "new", "Build authentication")
	id := taskIDs(t, dir)[0]
	cat := "ops/" + id[:2]
	mustRun(t, dir, "cat", "new", cat)

	mustRun(t, dir, "add", cat, "Rotate keys")

	for _, tk := range boardOf(t, dir).Tasks {
		if tk.Title != "Rotate keys" {
			continue
		}
		if tk.ParentID != "" {
			t.Fatalf("Rotate keys was filed under task %s, want a root story in %q", tk.ParentID, cat)
		}
		return
	}
	t.Fatal("Rotate keys was not created")
}

// Adding under a finished story pulls it back to in-progress, and the tree
// marks the story's row beside the new task's.
func TestAddUnderADoneStoryMarksThePulledStory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	mustRun(t, dir, "done", story)

	out := mustRun(t, dir, "add", story, "Session storage")

	if n := strings.Count(out, "<<<"); n != 2 {
		t.Errorf("output carries %d highlights, want 2 (the task and the story):\n%s", n, out)
	}
	var storyMarked bool
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "<<<") && strings.Contains(line, "Build authentication") {
			storyMarked = true
		}
	}
	if !storyMarked {
		t.Errorf("the pulled story's row is not marked:\n%s", out)
	}
	if got := resolveTask(t, boardOf(t, dir), story).Status; got != task.StatusInProgress {
		t.Errorf("story is %v, want in-progress", got)
	}
}
