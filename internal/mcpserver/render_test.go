package mcpserver

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// open is an app on a fresh temporary repository.
func open(t *testing.T) *app.App {
	t.Helper()
	a, err := app.Open(testrepo.New(t))
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

// mk creates a task and returns it.
func mk(t *testing.T, a *app.App, title, parent, desc, cat string) *task.Task {
	t.Helper()
	c, err := a.Create(title, parent, desc, cat)
	if err != nil {
		t.Fatalf("Create %q: %v", title, err)
	}
	return c.Task
}

func ref(t *task.Task) string { return t.Alias + "/" + t.ID[:7] }

func TestLineSignsAndAlias(t *testing.T) {
	t.Parallel()

	a := open(t)
	var ts []*task.Task
	for _, title := range []string{"p", "i", "r", "d", "c"} {
		ts = append(ts, mk(t, a, title, "", "", ""))
	}
	for i, s := range []task.Status{task.StatusPending, task.StatusInProgress, task.StatusInReview, task.StatusDone, task.StatusCancelled} {
		if s != task.StatusPending {
			if _, err := a.SetStatuses([]string{ts[i].ID}, s, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	b := a.Board()
	for i, sign := range []string{".", "~", "?", "x", "-"} {
		got := Line(b.Tasks[ts[i].ID])
		want := sign + " " + ref(ts[i]) + "  " + ts[i].Title
		if got != want {
			t.Errorf("Line = %q, want %q", got, want)
		}
	}
}

func TestLineTruncatesOnWordBoundary(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("word ", 14) // 70 chars
	got := compactTitle(long)
	want := strings.TrimRight(long[:54], " ") + "..."
	if got != want {
		t.Errorf("compactTitle = %q, want %q", got, want)
	}
	exact := strings.Repeat("a", 60)
	if got := compactTitle(exact); got != exact {
		t.Errorf("60-char title cut: %q", got)
	}
	if got := compactTitle(strings.Repeat("a", 70)); got != strings.Repeat("a", 57)+"..." {
		t.Errorf("no-space title = %q", got)
	}
}

func TestLineMarksDescription(t *testing.T) {
	t.Parallel()

	a := open(t)
	x := mk(t, a, "has desc", "", "details", "")
	if got := Line(a.Board().Tasks[x.ID]); !strings.HasSuffix(got, "  has desc (...)") {
		t.Errorf("Line = %q", got)
	}
	// Only control characters (written by another client): view_tasks shows
	// nothing, so no marker.
	y := *a.Board().Tasks[x.ID]
	y.Description = ""
	if got := Line(&y); strings.HasSuffix(got, "(...)") {
		t.Errorf("Line = %q, want no marker", got)
	}
}

func TestListGroupsByCategory(t *testing.T) {
	t.Parallel()

	a := open(t)
	if got := listText(a.Board(), false); got != "No tasks" {
		t.Errorf("empty list = %q", got)
	}
	for _, c := range []string{"prototype", "after prototype"} {
		if _, err := a.NewCategory(c); err != nil {
			t.Fatal(err)
		}
	}
	p := mk(t, a, "P story", "", "", "prototype")
	l := mk(t, a, "L story", "", "", "after prototype")
	u := mk(t, a, "U story", "", "", "")
	d := mk(t, a, "Done story", "", "", "prototype")
	if _, err := a.SetStatuses([]string{d.ID}, task.StatusDone, true); err != nil {
		t.Fatal(err)
	}
	got := listText(a.Board(), false)
	want := "## prototype\n" + Line(a.Board().Tasks[p.ID]) + "\n\n" +
		"## after prototype\n" + Line(a.Board().Tasks[l.ID]) + "\n\n" +
		"## (no category)\n" + Line(a.Board().Tasks[u.ID])
	if got != want {
		t.Errorf("list =\n%s\nwant\n%s", got, want)
	}
}

func TestListTodoShowsMatchesWithAncestors(t *testing.T) {
	t.Parallel()

	a := open(t)
	if got := treeText(a.Board(), render.HasTodo(""), "No todo tasks"); got != "No todo tasks" {
		t.Errorf("empty = %q", got)
	}
	s := mk(t, a, "story", "", "", "")
	c := mk(t, a, "child", s.ID, "", "")
	g := mk(t, a, "grand", c.ID, "", "")
	if _, err := a.SetLabels(g.ID, []string{"todo/ui"}, nil); err != nil {
		t.Fatal(err)
	}
	b := a.Board()
	want := "## (no category)\n" + Line(b.Tasks[s.ID]) + "\n  " + Line(b.Tasks[c.ID]) + "\n    " + Line(b.Tasks[g.ID])
	if got := treeText(b, render.HasTodo(""), "No todo tasks"); got != want {
		t.Errorf("todo =\n%s\nwant\n%s", got, want)
	}
	if got := treeText(b, render.HasTodo("ui"), "No todo tasks"); got != want {
		t.Errorf("todo ui =\n%s", got)
	}
	if got := treeText(b, render.HasTodo("other"), "No todo tasks"); got != "No todo tasks" {
		t.Errorf("todo other = %q", got)
	}
}

func TestViewBlock(t *testing.T) {
	t.Parallel()

	a := open(t)
	if _, err := a.NewCategory("prototype"); err != nil {
		t.Fatal(err)
	}
	s := mk(t, a, "story", "", "", "prototype")
	c := mk(t, a, "child", s.ID, "the description\nsecond line", "")
	mk(t, a, "grand", c.ID, "", "")
	if _, err := a.SetLabels(c.ID, []string{"a", "b"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(c.ID, "looks good"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetStatuses([]string{c.ID}, task.StatusInProgress, false); err != nil {
		t.Fatal(err)
	}
	b := a.Board()
	child := b.Tasks[c.ID]
	want := "# " + ref(c) + ": child\n" +
		"status: in-progress\n" +
		"parent: " + ref(s) + "\n" +
		"labels: a, b\n" +
		"\nthe description\nsecond line\n" +
		"\n## Subtasks\n" + Line(b.Children[c.ID][0]) + "\n" +
		"\n## Comments\n" +
		"Test User, " + child.Comments[0].At.Local().Format(commentTimeLayout) + ":\nlooks good"
	if got := viewText(b, []string{c.ID}, nil); got != want {
		t.Errorf("view =\n%s\nwant\n%s", got, want)
	}
	want = "# " + ref(s) + ": story\nstatus: pending\ncategory: prototype\n\n## Subtasks\n" + Line(child)
	if got := viewText(b, []string{s.ID}, nil); got != want {
		t.Errorf("root view =\n%s\nwant\n%s", got, want)
	}
}

func TestViewBadRefIsStub(t *testing.T) {
	t.Parallel()

	a := open(t)
	x := mk(t, a, "good", "", "", "")
	got := viewText(a.Board(), []string{"zz", x.ID}, nil)
	blocks := strings.Split(got, "\n\n---\n\n")
	if len(blocks) != 2 {
		t.Fatalf("blocks = %q", blocks)
	}
	if !strings.HasPrefix(blocks[0], "# zz: ") || strings.Contains(blocks[0], "\n") {
		t.Errorf("stub = %q", blocks[0])
	}
	if !strings.HasPrefix(blocks[1], "# "+ref(x)+": good") {
		t.Errorf("second = %q", blocks[1])
	}
}

func TestRenderStripsControl(t *testing.T) {
	t.Parallel()

	a := open(t)
	// The writers refuse control characters, so the hostile text, as another
	// git-bug client could have stored it, is put on the loaded board.
	x := mk(t, a, "plain", "", "", "")
	x.Title = "bad\x1b[31m\u009b1m"
	x.Description = "desc\x1b[31m\u009b1m"
	x.Labels = []string{"lab\u009b"}
	x.Comments = []task.Comment{{Author: "me\x1b", Body: "note\x1b[0m\u009b1m"}}
	for name, out := range map[string]string{
		"list": listText(a.Board(), false),
		"view": viewText(a.Board(), []string{x.ID}, nil),
	} {
		if strings.ContainsAny(out, "\x1b\u009b") {
			t.Errorf("%s output holds ESC or CSI: %q", name, out)
		}
	}
}

const (
	stubNewer   = "a1b2c3d4e5f60000000000000000000000000001"
	stubDamaged = "c1b2c3d4e5f60000000000000000000000000003"
	idKid       = "8k1kkkk0000000000000000000000000000000k1"
	idStory     = "9f1ffff0000000000000000000000000000000f1"
)

// stubBoard: story f1 with a newer-tasker stub as its subtask, kid k1 under
// that stub, and a damaged stub.
func stubBoard() *task.Board {
	return task.NewBoardWith([]task.Snapshot{
		{ID: idStory, Title: "Story", Labels: []string{task.AliasPrefix + "f1", task.OrdPrefix + "a"}},
		{ID: idKid, Title: "Kid", Labels: []string{task.AliasPrefix + "k1", task.OrdPrefix + "a", task.ParentPrefix + stubNewer}},
	}, []task.Unreadable{
		{ID: stubNewer, Newer: true},
		{ID: stubDamaged, Reason: "bad op"},
	})
}

// A task that cannot be read is a one-line block in view_tasks, as tasker
// view words it, not a refusal; and a subtask line names it instead of an
// empty title.
func TestViewUnreadableTask(t *testing.T) {
	t.Parallel()

	b := stubBoard()
	got := viewText(b, []string{stubNewer, stubDamaged[:7]}, nil)
	want := "# " + stubNewer + ": needs a newer tasker\n\n---\n\n# " + stubDamaged + ": cannot be read: bad op"
	if got != want {
		t.Errorf("view:\n%s\nwant:\n%s", got, want)
	}
	kid := viewText(b, []string{"k1"}, nil)
	if !strings.Contains(kid, "# k1/"+idKid[:7]+": Kid") {
		t.Errorf("kid view:\n%s", kid)
	}
	for _, s := range b.Stubs() {
		if line := Line(s); !strings.HasPrefix(line, "! ") || !strings.Contains(line, s.Unreadable.Text()) {
			t.Errorf("stub line = %q", line)
		}
	}
}

// list_tasks and its todo form end with the CLI's warnings for the tasks the
// board could not read.
func TestListEndsWithUnreadableWarnings(t *testing.T) {
	t.Parallel()

	b := stubBoard()
	tail := "\n\nwarning: 1 task needs a newer tasker\nwarning: task " + stubDamaged[:7] + " cannot be read: bad op"
	for name, got := range map[string]string{"list": listText(b, false), "todo": treeText(b, render.HasTodo(""), "No todo tasks")} {
		if !strings.HasSuffix(got, tail) {
			t.Errorf("%s:\n%s", name, got)
		}
	}
	if got := listText(task.NewBoard(nil), false); got != "No tasks" {
		t.Errorf("empty board list = %q", got)
	}
}
