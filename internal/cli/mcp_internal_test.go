package cli

import (
	"bytes"
	"context"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greendwin/tasker/internal/testrepo"
)

// A signal ends the server with the interrupt's exit status and message, not
// "context canceled".
func TestMcpInterruptedExitStatus(t *testing.T) {
	old := mcpSignals
	t.Cleanup(func() { mcpSignals = old })
	for _, c := range []struct {
		sig  os.Signal
		code int
	}{{os.Interrupt, 130}, {syscall.SIGTERM, 143}} {
		dir := testrepo.New(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		mcpSignals = func() (context.Context, func() os.Signal, func()) {
			return ctx, func() os.Signal { return c.sig }, func() {}
		}
		e, out := testEnv(dir, nil)
		code := runEnv(e, []string{"mcp"}, nil)
		errOut := e.stderr.(*bytes.Buffer).String()
		if code != c.code || out.String() != "" || errOut != "tasker: interrupted\n" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", c.sig, code, out, errOut)
		}
	}
}

// Outside a git repository the server still starts and refuses each call with
// tasker's message, so a user-scope registration works in every session.
func TestMcpOutsideRepoServes(t *testing.T) {
	ct, st := mcp.NewInMemoryTransports()
	old := mcpTransport
	mcpTransport = func() mcp.Transport { return st }
	t.Cleanup(func() { mcpTransport = old })

	e, out := testEnv(t.TempDir(), nil)
	exit := make(chan int, 1)
	go func() { exit <- runEnv(e, []string{"mcp"}, nil) }()

	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) == 0 {
		t.Fatalf("ListTools: %v, %v", tools, err)
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_tasks", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if !res.IsError || !strings.HasPrefix(text, "tasker: not a git repository:") {
		t.Errorf("list_tasks: isError %v, text %q", res.IsError, text)
	}
	_ = cs.Close()
	if code := <-exit; code != 0 || out.String() != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, e.stderr.(*bytes.Buffer).String())
	}
}
