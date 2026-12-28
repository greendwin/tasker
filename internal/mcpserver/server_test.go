package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// connect serves the repository in dir over in-memory transports and returns
// the client session.
func connect(t *testing.T, dir string) *mcp.ClientSession {
	t.Helper()
	a, err := app.OpenWatching(dir)
	if err != nil {
		t.Fatalf("OpenWatching: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ct, st := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- New(a, "test").Run(ctx, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		cancel()
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		cancel()
		<-done
		_ = a.Close()
	})
	return cs
}

// callText calls a tool and returns its text content and its isError flag.
func callText(t *testing.T, cs *mcp.ClientSession, tool string, args any) (string, bool) {
	t.Helper()
	out, isErr, err := callTextErr(cs, tool, args)
	if err != nil {
		t.Fatal(err)
	}
	return out, isErr
}

// callTextErr is callText for goroutines: a failed call is returned, not
// reported with FailNow.
func callTextErr(cs *mcp.ClientSession, tool string, args any) (string, bool, error) {
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return "", false, fmt.Errorf("CallTool %s: %w", tool, err)
	}
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String(), res.IsError, nil
}

func TestListToolsNamesReadTools(t *testing.T) {
	t.Parallel()

	cs := connect(t, testrepo.New(t))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	props := map[string]map[string]any{}
	for _, tool := range res.Tools {
		m, _ := tool.InputSchema.(map[string]any)
		p, _ := m["properties"].(map[string]any)
		props[tool.Name] = p
	}
	for tool, params := range map[string][]string{
		"list_tasks": {"todo", "todo_scope"},
		"view_tasks": {"task_refs"},
		"journal":    {"task_refs", "count", "since"},
	} {
		p, ok := props[tool]
		if !ok {
			t.Errorf("tool %s missing", tool)
			continue
		}
		for _, name := range params {
			if _, ok := p[name]; !ok {
				t.Errorf("%s lacks parameter %s: %v", tool, name, p)
			}
		}
	}
}

func TestListTasksTool(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	x := mk(t, a, "story", "", "", "")
	_ = a.Close()
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "list_tasks", map[string]any{})
	if isErr || !strings.Contains(out, "## (no category)\n. "+ref(x)+"  story") {
		t.Errorf("list_tasks = %q (isError %v)", out, isErr)
	}
	if out, isErr := callText(t, cs, "list_tasks", map[string]any{"todo": true, "todo_scope": "a b"}); !isErr {
		t.Errorf("bad scope accepted: %q", out)
	}
	if out, _ := callText(t, cs, "list_tasks", map[string]any{"todo": true}); out != "No todo tasks" {
		t.Errorf("todo = %q", out)
	}
}

func TestServerSeesOtherProcessWrites(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	x := mk(t, a, "watched", "", "", "")
	cs := connect(t, dir)
	if out, _ := callText(t, cs, "view_tasks", map[string]any{"task_refs": []string{x.ID}}); !strings.Contains(out, "status: pending") {
		t.Fatalf("before: %q", out)
	}
	if _, err := a.SetStatuses([]string{x.ID}, task.StatusInProgress, false); err != nil {
		t.Fatal(err)
	}
	_ = a.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		out, _ := callText(t, cs, "view_tasks", map[string]any{"task_refs": []string{x.ID}})
		if strings.Contains(out, "status: in-progress") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never saw the write: %q", out)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestConcurrentCallsSerialised(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	x := mk(t, a, "story", "", "", "")
	_ = a.Close()
	cs := connect(t, dir)

	var wg sync.WaitGroup
	errs := make(chan string, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tool, args := "list_tasks", any(map[string]any{})
			if i%2 == 1 {
				tool, args = "view_tasks", map[string]any{"task_refs": []string{x.ID}}
			}
			out, isErr, err := callTextErr(cs, tool, args)
			if err != nil {
				errs <- err.Error()
			} else if isErr {
				errs <- fmt.Sprintf("%s: %s", tool, out)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// A Reload that fails after the change signal was taken is retried by the
// next call, not forgotten.
func TestFailedReloadIsRetried(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.OpenWatching(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	x := mk(t, a, "story", "", "", "")
	s := New(a, "test")
	// Drain whatever the setup write signalled.
	_ = s.do(func(*app.App) error { return nil })

	fail := true
	s.reload = func() error {
		if fail {
			return fmt.Errorf("boom")
		}
		return a.Reload()
	}
	other, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.SetStatuses([]string{x.ID}, task.StatusInProgress, false); err != nil {
		t.Fatal(err)
	}
	_ = other.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := s.do(func(*app.App) error { return nil }); err != nil {
			break // the signal arrived and the reload failed
		}
		if time.Now().After(deadline) {
			t.Fatal("no change signal")
		}
		time.Sleep(50 * time.Millisecond)
	}
	fail = false
	var got task.Status
	if err := s.do(func(a *app.App) error { got = a.Board().Tasks[x.ID].Status; return nil }); err != nil {
		t.Fatal(err)
	}
	if got != task.StatusInProgress {
		t.Errorf("status = %v after the retried reload, want in-progress", got)
	}
}

// toolNames lists the tools a session's server offers, sorted.
func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

// Without a board the server offers every tool and refuses each call with the
// error opening the board gave.
func TestWithoutBoardRefusesEveryTool(t *testing.T) {
	t.Parallel()

	const msg = "tasker: not a git repository: X, or any of its parents"
	ctx, cancel := context.WithCancel(context.Background())
	ct, st := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- NewWithoutBoard(errors.New(msg), "test").Run(ctx, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		cancel()
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		cancel()
		<-done
	})

	want := toolNames(t, connect(t, testrepo.New(t)))
	if got := toolNames(t, cs); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("tools = %v, want %v", got, want)
	}
	for _, c := range []struct {
		tool string
		args any
	}{{"list_tasks", map[string]any{}}, {"create_task", map[string]any{"title": "t"}}} {
		if out, isErr := callText(t, cs, c.tool, c.args); !isErr || out != msg {
			t.Errorf("%s: isError %v, text %q", c.tool, isErr, out)
		}
	}
}

// A write another process makes between two calls is seen by the second,
// though no change signal came: the server compares the board tip on every
// call. The server's app here does not watch at all, so only the tip can tell.
func TestCallSeesAWriteMadeJustBefore(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	x := mk(t, a, "story", "", "", "")
	reopened := 0
	s := New(a, "test").WithReopen(func() (*app.App, error) {
		reopened++
		return app.Open(dir)
	})
	defer func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	status := func() task.Status {
		t.Helper()
		var got task.Status
		if err := s.do(func(a *app.App) error { got = a.Board().Tasks[x.ID].Status; return nil }); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := status(); got != task.StatusPending {
		t.Fatalf("status = %v, want pending", got)
	}
	other, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.SetStatuses([]string{x.ID}, task.StatusInProgress, false); err != nil {
		t.Fatal(err)
	}
	_ = other.Close()
	if got := status(); got != task.StatusInProgress {
		t.Errorf("status = %v after another process started it, want in-progress", got)
	}

	// The server's own write records the new tip: the next call loads nothing.
	before := reopened
	if err := s.do(func(a *app.App) error {
		_, err := a.SetStatuses([]string{x.ID}, task.StatusInReview, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := status(); got != task.StatusInReview || reopened != before {
		t.Errorf("status = %v, reopened %d times after the server's own write; want in-review and none", got, reopened-before)
	}
}

// A write another process lands while a call runs is loaded by the next call,
// whether the call only read or wrote on top of it. The server's app does not
// watch, so only the tip can tell.
func TestCallSeesAWriteMadeDuringTheLast(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name string
		fn   func(a *app.App, own string) error
	}{
		{"read", func(*app.App, string) error { return nil }},
		{"write", func(a *app.App, own string) error {
			_, err := a.SetStatuses([]string{own}, task.StatusInReview, false)
			return err
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			a, err := app.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			x, y := mk(t, a, "theirs", "", "", ""), mk(t, a, "ours", "", "", "")
			s := New(a, "test").WithReopen(func() (*app.App, error) { return app.Open(dir) })
			defer func() {
				if err := s.Close(); err != nil {
					t.Errorf("Close: %v", err)
				}
			}()

			if err := s.do(func(a *app.App) error {
				seed(t, dir, func(other *app.App) {
					if _, err := other.SetStatuses([]string{x.ID}, task.StatusInProgress, false); err != nil {
						t.Fatal(err)
					}
				})
				return c.fn(a, y.ID)
			}); err != nil {
				t.Fatal(err)
			}

			var got task.Status
			if err := s.do(func(a *app.App) error { got = a.Board().Tasks[x.ID].Status; return nil }); err != nil {
				t.Fatal(err)
			}
			if got != task.StatusInProgress {
				t.Errorf("status = %v, want the in-progress written during the last call", got)
			}
		})
	}
}

// todo_scope implies todo, and all is every scope, as list --todo=all is.
func TestListTasksTodoScopeImpliesTodo(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	plain := mk(t, a, "plain", "", "", "")
	ui := mk(t, a, "scoped", "", "", "")
	mk(t, a, "unmarked", "", "", "")
	for id, label := range map[string]string{plain.ID: task.TodoScope(""), ui.ID: task.TodoScope("ui")} {
		if _, err := a.SetLabels(id, []string{label}, nil); err != nil {
			t.Fatal(err)
		}
	}
	_ = a.Close()
	cs := connect(t, dir)
	out, isErr := callText(t, cs, "list_tasks", map[string]any{"todo_scope": "ui"})
	if isErr || !strings.Contains(out, "scoped") || strings.Contains(out, "plain") || strings.Contains(out, "unmarked") {
		t.Errorf("todo_scope ui = %q (isError %v)", out, isErr)
	}
	out, isErr = callText(t, cs, "list_tasks", map[string]any{"todo_scope": "all"})
	if isErr || !strings.Contains(out, "scoped") || !strings.Contains(out, "plain") || strings.Contains(out, "unmarked") {
		t.Errorf("todo_scope all = %q (isError %v)", out, isErr)
	}
}

func TestViewTasksNeedsARef(t *testing.T) {
	t.Parallel()

	cs := connect(t, testrepo.New(t))
	for _, args := range []map[string]any{{"task_refs": []string{}}} {
		if out, isErr := callText(t, cs, "view_tasks", args); !isErr || !strings.Contains(out, "at least one task") {
			t.Errorf("view_tasks %v = %q (isError %v)", args, out, isErr)
		}
	}
}
