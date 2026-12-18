package cli

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/mcpserver"
)

func newMcpCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Serve tasker's tools to an agent over MCP (stdio)",
		Long: "Serve tasker's tools to an agent over MCP, on stdin and stdout. The board stays\n" +
			"open while the server runs and follows changes other taskers make. The server\n" +
			"ends when the client closes stdin, or on SIGINT or SIGTERM once a write in\n" +
			"progress has finished. It never syncs.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMcp(e)
		},
	}
}

func runMcp(e *env) (err error) {
	a, err := e.openWatching()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()
	// The server ends itself on a signal: a write in progress holds it back
	// (interrupt.Hold), and the held signal is reported by the server's own
	// exit, not by the hold ending the process.
	defer interrupt.CallerExits()()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return mcpserver.New(a, buildVersion()).Run(ctx, &mcp.StdioTransport{})
}
