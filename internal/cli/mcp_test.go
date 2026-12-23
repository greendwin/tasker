package cli_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

func TestMcpListedInHelp(t *testing.T) {
	t.Parallel()

	if out := mustRun(t, testrepo.New(t), "mcp", "--help"); !strings.Contains(out, "tasker mcp") {
		t.Errorf("mcp --help = %q", out)
	}
	root := mustRun(t, testrepo.New(t), "--help")
	if !strings.Contains(root, "Serve tasker's tools to an agent over MCP (stdio)") {
		t.Errorf("root help does not list mcp:\n%s", root)
	}
}

func TestMcpRefusesArguments(t *testing.T) {
	t.Parallel()

	_, stderr, code := run(t, testrepo.New(t), "mcp", "extra")
	if code != 1 || !strings.HasPrefix(stderr, "tasker:") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}
