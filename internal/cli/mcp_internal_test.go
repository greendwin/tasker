package cli

import (
	"bytes"
	"context"
	"os"
	"syscall"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// A signal ends the server with the interrupt's exit status and message, not
// "context canceled".
func TestMcpInterruptedExitStatus(t *testing.T) {
	for _, c := range []struct {
		sig  os.Signal
		code int
	}{{os.Interrupt, 130}, {syscall.SIGTERM, 143}} {
		dir := testrepo.New(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		old := mcpSignals
		mcpSignals = func() (context.Context, func() os.Signal, func()) {
			return ctx, func() os.Signal { return c.sig }, func() {}
		}
		e, out := testEnv(dir, nil)
		code := runEnv(e, []string{"mcp"}, nil)
		mcpSignals = old
		errOut := e.stderr.(*bytes.Buffer).String()
		if code != c.code || out.String() != "" || errOut != "tasker: interrupted\n" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", c.sig, code, out, errOut)
		}
	}
}
