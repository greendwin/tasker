package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// tip is the commit refs/tasker/data points at.
func tip(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "refs/tasker/data").Output()
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// commits is the number of commits on refs/tasker/data.
func commits(t *testing.T, dir string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-list", "--count", "refs/tasker/data").Output()
	if err != nil {
		t.Fatalf("rev-list: %v", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("rev-list: %v", err)
	}
	return n
}

// seed opens dir, runs fn and closes the app again.
func seed(t *testing.T, dir string, fn func(a *app.App)) {
	t.Helper()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	fn(a)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
}

// board reads the board of dir fresh.
func board(t *testing.T, dir string) *task.Board {
	t.Helper()
	var b *task.Board
	seed(t, dir, func(a *app.App) { b = a.Board() })
	return b
}

// decode reads the Mutation out of a tool's text and the raw keys beside it.
func decode(t *testing.T, out string, isErr bool) (Mutation, map[string]any) {
	t.Helper()
	if isErr {
		t.Fatalf("tool error: %s", out)
	}
	var m Mutation
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("result %q is not a mutation: %v", out, err)
	}
	var raw map[string]any
	_ = json.Unmarshal([]byte(out), &raw)
	return m, raw
}

func TestCreateRootInCategory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seed(t, dir, func(a *app.App) {
		if _, err := a.NewCategory("prototype"); err != nil {
			t.Fatal(err)
		}
	})
	cs := connect(t, dir)
	before := commits(t, dir)
	out, isErr := callText(t, cs, "create_task", map[string]any{"title": "x", "category": "prototype"})
	m, raw := decode(t, out, isErr)
	if m.Status != "pending" || m.ID == "" || m.Alias == "" {
		t.Errorf("mutation = %+v", m)
	}
	if _, ok := raw["affected"]; ok {
		t.Errorf("affected present: %s", out)
	}
	b := board(t, dir)
	got := b.Tasks[m.ID]
	if got == nil || got.Title != "x" || b.CategoryByID[got.CatID] == nil || b.CategoryByID[got.CatID].Name != "prototype" {
		t.Errorf("stored task = %+v", got)
	}
	if n := commits(t, dir); n != before+1 {
		t.Errorf("commits %d -> %d, want one new", before, n)
	}
}

func TestCreateUnderParentPullsBack(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p *task.Task
	seed(t, dir, func(a *app.App) {
		p = mk(t, a, "parent", "", "", "")
		if _, err := a.SetStatuses([]string{p.ID}, task.StatusInReview, false); err != nil {
			t.Fatal(err)
		}
	})
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "create_task", map[string]any{"title": "kid", "parent": p.Alias})
	m, _ := decode(t, out, isErr)
	if len(m.Affected) != 1 || m.Affected[0] != ref(p) {
		t.Errorf("affected = %v, want [%s]", m.Affected, ref(p))
	}
	if b := board(t, dir); b.Tasks[m.ID].ParentID != p.ID {
		t.Error("kid is not under the parent")
	}
}

func TestCreateParentAndCategoryRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p *task.Task
	seed(t, dir, func(a *app.App) {
		if _, err := a.NewCategory("prototype"); err != nil {
			t.Fatal(err)
		}
		p = mk(t, a, "parent", "", "", "")
	})
	cs := connect(t, dir)
	before := tip(t, dir)
	out, isErr := callText(t, cs, "create_task", map[string]any{"title": "k", "parent": p.Alias, "category": "prototype"})
	if !isErr || !strings.Contains(out, app.ErrCategoryOnChild.Error()) {
		t.Errorf("out = %q, isError %v", out, isErr)
	}
	if tip(t, dir) != before {
		t.Error("board changed")
	}
}

func TestEditTitle(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var x *task.Task
	seed(t, dir, func(a *app.App) {
		x = mk(t, a, "old", "", "", "")
		if _, err := a.SetStatuses([]string{x.ID}, task.StatusInProgress, false); err != nil {
			t.Fatal(err)
		}
	})
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "edit_task", map[string]any{"task_ref": ref(x), "title": "new"})
	m, _ := decode(t, out, isErr)
	if m.Status != "in-progress" || m.ID != x.ID {
		t.Errorf("mutation = %+v", m)
	}
	if got := board(t, dir).Tasks[x.ID]; got.Title != "new" || got.Status != task.StatusInProgress {
		t.Errorf("task = %+v", got)
	}
	before := tip(t, dir)
	if out, isErr := callText(t, cs, "edit_task", map[string]any{"task_ref": x.Alias}); !isErr || out != "tasker: nothing to edit: pass title or description" {
		t.Errorf("empty edit: %q, %v", out, isErr)
	}
	if tip(t, dir) != before {
		t.Error("board changed")
	}
}

func TestStatusTools(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var x *task.Task
	seed(t, dir, func(a *app.App) { x = mk(t, a, "x", "", "", "") })
	cs := connect(t, dir)
	for _, step := range []struct{ tool, status string }{
		{"start_task", "in-progress"},
		{"review_task", "in-review"},
		{"reset_task", "pending"},
		{"finish_task", "done"},
		{"reset_task", "pending"},
		{"cancel_task", "cancelled"},
	} {
		out, isErr := callText(t, cs, step.tool, map[string]any{"task_ref": x.Alias})
		m, _ := decode(t, out, isErr)
		if m.Status != step.status || m.ID != x.ID || m.Alias != x.Alias {
			t.Errorf("%s: %+v, want status %s", step.tool, m, step.status)
		}
		if got := board(t, dir).Tasks[x.ID].Status.String(); got != step.status {
			t.Errorf("%s: stored %s", step.tool, got)
		}
	}
}

func TestFinishWithOpenSubtasksRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, k *task.Task
	seed(t, dir, func(a *app.App) {
		p = mk(t, a, "parent", "", "", "")
		k = mk(t, a, "kid", p.ID, "", "")
	})
	cs := connect(t, dir)
	before := tip(t, dir)
	out, isErr := callText(t, cs, "finish_task", map[string]any{"task_ref": p.Alias})
	want := "tasker: task " + ref(p) + " has 1 unfinished subtask (" + ref(k) + "); Finish them first, or pass force: true"
	if !isErr || out != want {
		t.Errorf("out = %q, isError %v", out, isErr)
	}
	if tip(t, dir) != before {
		t.Error("board changed")
	}
}

// The review refusal keeps "open": only open subtasks block a review, where a
// close is blocked by every unfinished one, those in review included.
func TestReviewWithOpenSubtasksSaysOpen(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, k *task.Task
	seed(t, dir, func(a *app.App) {
		p = mk(t, a, "parent", "", "", "")
		k = mk(t, a, "kid", p.ID, "", "")
	})
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "review_task", map[string]any{"task_ref": p.Alias})
	want := "tasker: task " + ref(p) + " has 1 open subtask (" + ref(k) + "); Review them first, or pass force: true"
	if !isErr || out != want {
		t.Errorf("out = %q, isError %v, want %q", out, isErr, want)
	}
}

func TestFinishForceReportsAffected(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, k1, k2 *task.Task
	seed(t, dir, func(a *app.App) {
		p = mk(t, a, "parent", "", "", "")
		k1 = mk(t, a, "kid1", p.ID, "", "")
		k2 = mk(t, a, "kid2", p.ID, "", "")
	})
	cs := connect(t, dir)
	before := commits(t, dir)
	out, isErr := callText(t, cs, "finish_task", map[string]any{"task_ref": p.Alias, "force": true})
	m, _ := decode(t, out, isErr)
	if m.Status != "done" || len(m.Affected) != 2 {
		t.Fatalf("mutation = %+v", m)
	}
	want := map[string]bool{ref(k1): true, ref(k2): true}
	for _, a := range m.Affected {
		if !want[a] {
			t.Errorf("unexpected affected %s", a)
		}
	}
	if n := commits(t, dir) - before; n != 1 {
		t.Errorf("%d commits, want 1", n)
	}
}

// Finishing the last rework under a pulled-back parent leaves the parent in
// progress, and names no other task as affected (e5).
func TestFinishedReworkLeavesTheParentInProgress(t *testing.T) {
	t.Parallel()

	for _, tool := range []string{"finish_task", "cancel_task", "review_task"} {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			var p, k *task.Task
			seed(t, dir, func(a *app.App) {
				p = mk(t, a, "parent", "", "", "")
				k = mk(t, a, "kid", p.ID, "", "")
				for _, s := range []struct {
					id string
					to task.Status
				}{{p.ID, task.StatusInReview}, {k.ID, task.StatusInProgress}} {
					if _, err := a.SetStatuses([]string{s.id}, s.to, true); err != nil {
						t.Fatal(err)
					}
				}
			})
			out, isErr := callText(t, connect(t, dir), tool, map[string]any{"task_ref": k.Alias})
			m, _ := decode(t, out, isErr)
			if len(m.Affected) != 0 {
				t.Errorf("affected = %v, want none", m.Affected)
			}
			if got := board(t, dir).Tasks[p.ID].Status; got != task.StatusInProgress {
				t.Errorf("parent is %v, want in progress", got)
			}
		})
	}
}

func TestUnknownRefIsToolError(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seed(t, dir, func(a *app.App) { mk(t, a, "x", "", "", "") })
	cs := connect(t, dir)
	before := tip(t, dir)
	for _, tool := range []string{"start_task", "edit_task", "finish_task"} {
		args := map[string]any{"task_ref": "zz"}
		if tool == "edit_task" {
			args["title"] = "t"
		}
		out, isErr := callText(t, cs, tool, args)
		if !isErr || !strings.Contains(out, "zz") {
			t.Errorf("%s: %q, isError %v", tool, out, isErr)
		}
	}
	if out, isErr := callText(t, cs, "create_task", map[string]any{"title": "t", "parent": "zz"}); !isErr || !strings.Contains(out, "zz") {
		t.Errorf("create: %q, %v", out, isErr)
	}
	if tip(t, dir) != before {
		t.Error("board changed")
	}
}

func TestUnsafeDescriptionRefusedInMCPWords(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var x *task.Task
	seed(t, dir, func(a *app.App) { x = mk(t, a, "x", "", "", "") })
	cs := connect(t, dir)
	want := "tasker: description must be printable text"
	if out, isErr := callText(t, cs, "create_task", map[string]any{"title": "t", "description": "bad\x1b[0m"}); !isErr || out != want {
		t.Errorf("create: %q, %v", out, isErr)
	}
	if out, isErr := callText(t, cs, "edit_task", map[string]any{"task_ref": x.Alias, "description": "bad\x07"}); !isErr || out != want {
		t.Errorf("edit: %q, %v", out, isErr)
	}
}

// Several writes at once are serialised: none fails, and each is one task and
// one commit.
func TestConcurrentCreatesSerialised(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seed(t, dir, func(a *app.App) { mk(t, a, "first", "", "", "") })
	cs := connect(t, dir)
	const n = 5
	tasksBefore, commitsBefore := len(board(t, dir).Tasks), commits(t, dir)

	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out, isErr, err := callTextErr(cs, "create_task", map[string]any{"title": fmt.Sprintf("task %d", i)})
			if err != nil {
				errs <- err
			} else if isErr {
				errs <- fmt.Errorf("create_task %d: %s", i, out)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	if got := len(board(t, dir).Tasks); got != tasksBefore+n {
		t.Errorf("tasks %d -> %d, want %d new", tasksBefore, got, n)
	}
	if got := commits(t, dir); got != commitsBefore+n {
		t.Errorf("commits %d -> %d, want %d new", commitsBefore, got, n)
	}
}

// start_task on a subtask leaves its pending parent alone (k0).
func TestStartLeavesAPendingParentAlone(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var p, k *task.Task
	seed(t, dir, func(a *app.App) {
		p = mk(t, a, "parent", "", "", "")
		k = mk(t, a, "kid", p.ID, "", "")
	})
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "start_task", map[string]any{"task_ref": k.Alias})
	m, _ := decode(t, out, isErr)
	if len(m.Affected) != 0 {
		t.Errorf("affected = %v, want none", m.Affected)
	}
	if got := board(t, dir).Tasks[p.ID].Status; got != task.StatusPending {
		t.Errorf("parent = %v, want it left pending", got)
	}
}

// seedReclaim fills every two-character alias, closes the first task and
// returns it as it was when it still held its alias.
func seedReclaim(t *testing.T, dir string) *task.Task {
	t.Helper()
	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatal(err)
	}
	var first *task.Task
	if _, err := a.Command(func() (render.Summary, error) {
		for i := range task.AliasSpace2 {
			c, err := a.Create(fmt.Sprintf("Story %d", i), "", "", "")
			if err != nil {
				return render.Summary{}, err
			}
			if i == 0 {
				first = c.Task
			}
		}
		return render.Summary{Verb: "new"}, nil
	}); err != nil {
		t.Fatalf("seeding: %v", err)
	}
	if _, err := a.SetStatuses([]string{first.ID}, task.StatusDone, false); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	return first
}

func TestCreateTaskReportsTheReclaimedAlias(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	closed := seedReclaim(t, dir)
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "create_task", map[string]any{"title": "after the last alias"})
	m, _ := decode(t, out, isErr)
	if m.Alias != closed.Alias {
		t.Errorf("alias = %q, want the reclaimed %q", m.Alias, closed.Alias)
	}
	// The closed task has lost its alias: it is named by its id prefix.
	if want := closed.ID[:7]; m.Reclaimed != want {
		t.Errorf("reclaimed = %q, want %q: %s", m.Reclaimed, want, out)
	}
}

func TestCreateTaskReadBackFailureNamesTheReclaimedAlias(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	closed := seedReclaim(t, dir)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ct, st := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- New(a, "test").Run(ctx, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		cancel()
		<-done
		_ = a.Close()
	})
	a.SetReloadForTest(func(func() error) error { return errors.New("disk full") })

	out, isErr := callText(t, cs, "create_task", map[string]any{"title": "after the last alias"})
	if !isErr {
		t.Fatalf("no tool error: %s", out)
	}
	want := fmt.Sprintf("reclaimed from %s (%s)", closed.ID[:7], closed.Title)
	if !strings.HasSuffix(out, want) || strings.Contains(out, "\x1b") {
		t.Errorf("error %q does not end with %q", out, want)
	}
	if !strings.Contains(out, "disk full") {
		t.Errorf("error %q lost the cause", out)
	}
}

// An empty description clears it; one left out keeps it.
func TestEditClearsTheDescription(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var x *task.Task
	seed(t, dir, func(a *app.App) { x = mk(t, a, "x", "", "details", "") })
	cs := connect(t, dir)
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"task_ref": x.Alias, "title": "y"}, "details"},
		{map[string]any{"task_ref": x.Alias, "description": ""}, ""},
	} {
		out, isErr := callText(t, cs, "edit_task", c.args)
		decode(t, out, isErr)
		if got := board(t, dir).Tasks[x.ID]; got.Description != c.want || got.Title != "y" {
			t.Errorf("%v: title %q, description %q, want %q", c.args, got.Title, got.Description, c.want)
		}
	}
}

// Every tool that takes force carries the subtasks along and names them as
// affected, in one commit.
func TestForceCarriesTheSubtasks(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		tool     string
		from, to task.Status
	}{
		{"review_task", task.StatusPending, task.StatusInReview},
		{"reset_task", task.StatusDone, task.StatusPending},
		{"cancel_task", task.StatusPending, task.StatusCancelled},
	} {
		t.Run(c.tool, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			var p, k, g *task.Task
			seed(t, dir, func(a *app.App) {
				p = mk(t, a, "parent", "", "", "")
				k = mk(t, a, "kid", p.ID, "", "")
				g = mk(t, a, "grandkid", k.ID, "", "")
				if c.from != task.StatusPending {
					if _, err := a.SetStatuses([]string{p.ID}, c.from, true); err != nil {
						t.Fatal(err)
					}
				}
			})
			before := commits(t, dir)
			out, isErr := callText(t, connect(t, dir), c.tool, map[string]any{"task_ref": p.ID, "force": true})
			m, _ := decode(t, out, isErr)
			b := board(t, dir)
			want := []string{taskRef(b.Tasks[k.ID]), taskRef(b.Tasks[g.ID])}
			slices.Sort(want)
			slices.Sort(m.Affected)
			if !slices.Equal(m.Affected, want) || m.Status != c.to.String() {
				t.Errorf("status %s, affected %v, want %s, %v", m.Status, m.Affected, c.to, want)
			}
			for _, x := range []*task.Task{p, k, g} {
				if got := b.Tasks[x.ID].Status; got != c.to {
					t.Errorf("%s is %v, want %v", x.Title, got, c.to)
				}
			}
			if n := commits(t, dir); n != before+1 {
				t.Errorf("commits %d -> %d, want one new", before, n)
			}
		})
	}
}

// An ancestor ahead of the changed task is pulled back and named as affected.
func TestStatusToolsNameThePulledBackAncestors(t *testing.T) {
	t.Parallel()

	for _, tool := range []string{"start_task", "reset_task"} {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			var p, k *task.Task
			seed(t, dir, func(a *app.App) {
				p = mk(t, a, "parent", "", "", "")
				k = mk(t, a, "kid", p.ID, "", "")
				if _, err := a.SetStatuses([]string{p.ID}, task.StatusInReview, true); err != nil {
					t.Fatal(err)
				}
			})
			out, isErr := callText(t, connect(t, dir), tool, map[string]any{"task_ref": k.Alias})
			m, _ := decode(t, out, isErr)
			if want := []string{ref(p)}; !slices.Equal(m.Affected, want) {
				t.Errorf("affected = %v, want %v", m.Affected, want)
			}
			if got := board(t, dir).Tasks[p.ID].Status; got != task.StatusInProgress {
				t.Errorf("parent is %v, want in progress", got)
			}
		})
	}
}
