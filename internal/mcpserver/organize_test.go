package mcpserver

import (
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestMoveUnderParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, x *task.Task
	seed(t, dir, func(a *app.App) {
		p = mk(t, a, "parent", "", "", "")
		x = mk(t, a, "x", "", "", "")
	})
	cs := connect(t, dir)
	before := commits(t, dir)
	out, isErr := callText(t, cs, "move_task", map[string]any{"task_ref": x.Alias, "parent": ref(p)})
	m, _ := decode(t, out, isErr)
	if m.ID != x.ID || m.Status != "pending" {
		t.Errorf("mutation = %+v", m)
	}
	if got := board(t, dir).Tasks[x.ID]; got.ParentID != p.ID {
		t.Errorf("parent = %q, want %q", got.ParentID, p.ID)
	}
	if n := commits(t, dir); n != before+1 {
		t.Errorf("commits %d -> %d, want one new", before, n)
	}
}

func TestMoveToCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, x *task.Task
	seed(t, dir, func(a *app.App) {
		if _, err := a.NewCategory("prototype"); err != nil {
			t.Fatal(err)
		}
		p = mk(t, a, "parent", "", "", "")
		x = mk(t, a, "x", p.Alias, "", "")
	})
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "move_task", map[string]any{"task_ref": x.Alias, "category": "prototype"})
	decode(t, out, isErr)
	b := board(t, dir)
	got := b.Tasks[x.ID]
	if got.ParentID != "" || b.CategoryByID[got.CatID] == nil || b.CategoryByID[got.CatID].Name != "prototype" {
		t.Errorf("task = %+v", got)
	}
}

func TestMoveToRootKeepsCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, x *task.Task
	seed(t, dir, func(a *app.App) {
		if _, err := a.NewCategory("prototype"); err != nil {
			t.Fatal(err)
		}
		p = mk(t, a, "parent", "", "", "prototype")
		x = mk(t, a, "x", p.Alias, "", "")
	})
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "move_task", map[string]any{"task_ref": x.Alias})
	decode(t, out, isErr)
	b := board(t, dir)
	got := b.Tasks[x.ID]
	if got.ParentID != "" || got.CatID != b.Tasks[p.ID].CatID || got.CatID == "" {
		t.Errorf("task = %+v, parent category %q", got, b.Tasks[p.ID].CatID)
	}
}

func TestMoveParentAndCategoryRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, x *task.Task
	seed(t, dir, func(a *app.App) {
		if _, err := a.NewCategory("prototype"); err != nil {
			t.Fatal(err)
		}
		p = mk(t, a, "parent", "", "", "")
		x = mk(t, a, "x", "", "", "")
	})
	cs := connect(t, dir)
	before := tip(t, dir)
	out, isErr := callText(t, cs, "move_task", map[string]any{"task_ref": x.Alias, "parent": p.Alias, "category": "prototype"})
	if !isErr || !strings.Contains(out, "not both") {
		t.Errorf("out = %q, isError %v", out, isErr)
	}
	if tip(t, dir) != before {
		t.Error("board changed")
	}
}

func TestOrderTasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var a1, b1, c1 *task.Task
	seed(t, dir, func(a *app.App) {
		a1 = mk(t, a, "a", "", "", "")
		b1 = mk(t, a, "b", "", "", "")
		c1 = mk(t, a, "c", "", "", "")
	})
	cs := connect(t, dir)
	before := commits(t, dir)
	out, isErr := callText(t, cs, "order_tasks", map[string]any{"task_refs": []string{ref(a1), ref(c1), ref(b1)}})
	if isErr {
		t.Fatalf("tool error: %s", out)
	}
	want := Line(a1) + "\n" + Line(c1) + "\n" + Line(b1)
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	if n := commits(t, dir); n != before+1 {
		t.Errorf("commits %d -> %d, want one new", before, n)
	}
	var order []string
	for _, r := range board(t, dir).Roots {
		order = append(order, r.ID)
	}
	if strings.Join(order, ",") != strings.Join([]string{a1.ID, c1.ID, b1.ID}, ",") {
		t.Errorf("stored order = %v", order)
	}
	if out, isErr := callText(t, cs, "order_tasks", map[string]any{"task_refs": []string{a1.Alias}}); !isErr || out != "tasker: name the anchor and at least one task to place after it" {
		t.Errorf("lone ref: %q, %v", out, isErr)
	}
	if out, isErr := callText(t, cs, "order_tasks", map[string]any{"task_refs": []string{a1.Alias, b1.Alias, a1.Alias}}); !isErr ||
		out != "tasker: "+a1.ID+" is the anchor; name a different sibling to group it after" {
		t.Errorf("repeated anchor: %q, %v", out, isErr)
	}
}

func TestCommentTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var x *task.Task
	seed(t, dir, func(a *app.App) { x = mk(t, a, "x", "", "", "") })
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "comment_task", map[string]any{"task_ref": x.Alias, "body": "hello there"})
	m, _ := decode(t, out, isErr)
	if m.ID != x.ID {
		t.Errorf("mutation = %+v", m)
	}
	view, _ := callText(t, cs, "view_tasks", map[string]any{"task_refs": []string{x.Alias}})
	if !strings.Contains(view, "## Comments") || !strings.Contains(view, "hello there") {
		t.Errorf("view = %q", view)
	}
	before := tip(t, dir)
	out, isErr = callText(t, cs, "comment_task", map[string]any{"task_ref": x.Alias, "body": " \n"})
	if !isErr || !strings.Contains(out, app.ErrEmptyComment.Error()) {
		t.Errorf("empty: %q, %v", out, isErr)
	}
	if tip(t, dir) != before {
		t.Error("board changed")
	}
}

func TestLabelTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var x *task.Task
	seed(t, dir, func(a *app.App) { x = mk(t, a, "x", "", "", "") })
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "label_task", map[string]any{"task_ref": x.Alias, "add": []string{"todo"}})
	decode(t, out, isErr)
	list, _ := callText(t, cs, "list_tasks", map[string]any{"todo": true})
	if !strings.Contains(list, x.Alias) {
		t.Errorf("todo list = %q", list)
	}
	out, isErr = callText(t, cs, "label_task", map[string]any{"task_ref": x.Alias, "remove": []string{"todo"}})
	decode(t, out, isErr)
	if list, _ := callText(t, cs, "list_tasks", map[string]any{"todo": true}); list != "No todo tasks" {
		t.Errorf("after remove: %q", list)
	}
	before := tip(t, dir)
	for _, args := range []map[string]any{
		{"task_ref": x.Alias, "add": []string{"t:x"}},
		{"task_ref": x.Alias, "add": []string{"todo/all"}},
		{"task_ref": x.Alias},
	} {
		if out, isErr := callText(t, cs, "label_task", args); !isErr {
			t.Errorf("args %v accepted: %q", args, out)
		}
	}
	if tip(t, dir) != before {
		t.Error("board changed")
	}
}

// A pending task moved under one in review pulls it back, and names it.
func TestMoveNamesThePulledBackParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, x *task.Task
	seed(t, dir, func(a *app.App) {
		p = mk(t, a, "parent", "", "", "")
		x = mk(t, a, "x", "", "", "")
		if _, err := a.SetStatuses([]string{p.ID}, task.StatusInReview, false); err != nil {
			t.Fatal(err)
		}
	})
	out, isErr := callText(t, connect(t, dir), "move_task", map[string]any{"task_ref": x.Alias, "parent": p.Alias})
	m, _ := decode(t, out, isErr)
	if want := []string{ref(p)}; !slices.Equal(m.Affected, want) {
		t.Errorf("affected = %v, want %v", m.Affected, want)
	}
	if got := board(t, dir).Tasks[p.ID].Status; got != task.StatusInProgress {
		t.Errorf("parent is %v, want in progress", got)
	}
}

// A task ordered after one of another parent moves beneath that parent.
func TestOrderAcrossParents(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, k1, k2, x *task.Task
	seed(t, dir, func(a *app.App) {
		p = mk(t, a, "p", "", "", "")
		k1 = mk(t, a, "k1", p.ID, "", "")
		k2 = mk(t, a, "k2", p.ID, "", "")
		x = mk(t, a, "x", mk(t, a, "q", "", "", "").ID, "", "")
	})
	before := commits(t, dir)
	out, isErr := callText(t, connect(t, dir), "order_tasks", map[string]any{"task_refs": []string{k1.Alias, x.Alias}})
	if want := Line(k1) + "\n" + Line(x); isErr || out != want {
		t.Errorf("out = %q, isError %v, want %q", out, isErr, want)
	}
	var got []string
	for _, c := range board(t, dir).Children[p.ID] {
		got = append(got, c.ID)
	}
	if want := []string{k1.ID, x.ID, k2.ID}; !slices.Equal(got, want) {
		t.Errorf("subtasks = %v, want %v", got, want)
	}
	if n := commits(t, dir); n != before+1 {
		t.Errorf("commits %d -> %d, want one new", before, n)
	}
}

// A call that changes nothing succeeds and makes no commit.
func TestNoOpsMakeNoCommit(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, x *task.Task
	seed(t, dir, func(a *app.App) {
		if _, err := a.NewCategory("prototype"); err != nil {
			t.Fatal(err)
		}
		p = mk(t, a, "parent", "", "", "prototype")
		x = mk(t, a, "x", p.ID, "", "")
		if _, err := a.SetLabels(x.ID, []string{"todo"}, nil); err != nil {
			t.Fatal(err)
		}
	})
	cs := connect(t, dir)
	before := tip(t, dir)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"label_task", map[string]any{"task_ref": x.Alias, "add": []string{"todo"}}},
		{"label_task", map[string]any{"task_ref": x.Alias, "remove": []string{"gone"}}},
		{"move_task", map[string]any{"task_ref": x.Alias, "parent": p.Alias}},
		{"move_task", map[string]any{"task_ref": p.Alias, "category": "prototype"}},
		{"move_task", map[string]any{"task_ref": p.Alias}},
	} {
		out, isErr := callText(t, cs, c.tool, c.args)
		if m, _ := decode(t, out, isErr); m.ID == "" || len(m.Affected) != 0 {
			t.Errorf("%s %v: %+v", c.tool, c.args, m)
		}
		if tip(t, dir) != before {
			t.Fatalf("%s %v made a commit", c.tool, c.args)
		}
	}
}
