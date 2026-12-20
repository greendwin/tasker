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
