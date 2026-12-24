package mcpserver

import (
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
	before := atoi(commits(t, dir))
	out, isErr := callText(t, cs, "move_task", map[string]any{"task_ref": x.Alias, "parent": ref(p)})
	m, _ := decode(t, out, isErr)
	if m.ID != x.ID || m.Status != "pending" {
		t.Errorf("mutation = %+v", m)
	}
	if got := board(t, dir).Tasks[x.ID]; got.ParentID != p.ID {
		t.Errorf("parent = %q, want %q", got.ParentID, p.ID)
	}
	if n := atoi(commits(t, dir)); n != before+1 {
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
	before := atoi(commits(t, dir))
	out, isErr := callText(t, cs, "order_tasks", map[string]any{"task_refs": []string{ref(a1), ref(c1), ref(b1)}})
	if isErr {
		t.Fatalf("tool error: %s", out)
	}
	want := Line(a1) + "\n" + Line(c1) + "\n" + Line(b1)
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	if n := atoi(commits(t, dir)); n != before+1 {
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
