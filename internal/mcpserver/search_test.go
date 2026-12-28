package mcpserver

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestListTasksFilters(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.NewCategory("bugs"); err != nil {
		t.Fatal(err)
	}
	story := mk(t, a, "Sync the board", "", "", "bugs")
	win := mk(t, a, "Windows fails", story.ID, "a lock is held", "")
	down := mk(t, a, "Write it down", story.ID, "", "")
	old := mk(t, a, "Old work", "", "", "")
	for id, labels := range map[string][]string{win.ID: {"ui", "todo"}, down.ID: {"ui", "todo/x"}} {
		if _, err := a.SetLabels(id, labels, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.SetStatuses([]string{down.ID, old.ID}, task.StatusDone, true); err != nil {
		t.Fatal(err)
	}
	b := a.Board()
	bugs := "## bugs\n" + Line(b.Tasks[story.ID])
	winRow, downRow := "\n  "+Line(b.Tasks[win.ID]), "\n  "+Line(b.Tasks[down.ID])
	oldGroup := "## (no category)\n" + Line(b.Tasks[old.ID])
	_ = a.Close()

	cs := connect(t, dir)
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"no argument", map[string]any{}, bugs},
		{"all alone", map[string]any{"all": true}, bugs + "\n\n" + oldGroup},
		{"text", map[string]any{"text": "LOCK windows"}, bugs + winRow},
		{"blank text", map[string]any{"text": "  "}, bugs},
		{"text and all", map[string]any{"text": "w", "all": true}, bugs + winRow + downRow + "\n\n" + oldGroup},
		{"tag in the text", map[string]any{"text": "#tod"}, bugs + winRow},
		{"tag, text and all", map[string]any{"text": "#todo down", "all": true}, bugs + downRow},
		{"status", map[string]any{"status": []string{"done"}}, bugs + downRow + "\n\n" + oldGroup},
		{"label", map[string]any{"label": []string{"ui"}}, bugs + winRow},
		{"labels", map[string]any{"label": []string{"ui", "todo/x"}, "all": true}, bugs + downRow},
		{"category", map[string]any{"category": "bugs"}, bugs + winRow},
		{"parent", map[string]any{"parent": story.Alias}, bugs + winRow},
		{"todo", map[string]any{"todo": true}, bugs + winRow},
		{"todo and all", map[string]any{"todo": true, "all": true}, bugs + winRow + downRow},
		{"todo and text", map[string]any{"todo": true, "text": "windows"}, bugs + winRow},
		{"todo without a match", map[string]any{"todo": true, "text": "board"}, "No tasks match"},
		{"no match", map[string]any{"text": "nowhere"}, "No tasks match"},
	} {
		if out, isErr := callText(t, cs, "list_tasks", c.args); isErr || out != c.want {
			t.Errorf("%s (isError %v):\n%s\nwant\n%s", c.name, isErr, out, c.want)
		}
	}
	for name, c := range map[string]struct {
		args map[string]any
		want []string
	}{
		"status":   {map[string]any{"status": []string{"open"}}, []string{`"open"`, "pending", "in-progress", "in-review", "done", "cancelled"}},
		"parent":   {map[string]any{"parent": "zz9"}, []string{`"zz9"`}},
		"category": {map[string]any{"category": "nosuch"}, []string{`"nosuch"`}},
	} {
		out, isErr := callText(t, cs, "list_tasks", c.args)
		for _, w := range c.want {
			if !isErr || !strings.Contains(out, w) {
				t.Errorf("bad %s (isError %v) = %q, lacks %q", name, isErr, out, w)
			}
		}
	}
}
