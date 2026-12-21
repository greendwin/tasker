package cli

import (
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/mcpserver"
)

// mcpSignals listens for the signals that stop the server; a variable so a
// test can stand in for them.
var mcpSignals = listenSignals

// mcpTransport is the connection the server talks over: stdin and stdout, or
// what a test puts in their place.
var mcpTransport = func() mcp.Transport { return &mcp.StdioTransport{} }

func newMcpCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve tasker's tools to an agent over MCP (stdio)",
		Long: "Serve tasker's tools to an agent over MCP, on stdin and stdout. The board stays\n" +
			"open while the server runs and follows changes other taskers make. The server\n" +
			"ends when the client closes stdin, or on SIGINT or SIGTERM once a write in\n" +
			"progress has finished. It never syncs. Outside a git repository it still starts\n" +
			"and refuses each call.\n\n" +
			"tasker mcp install prints how to register it with Claude Code.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMcp(e)
		},
	}
	cmd.AddCommand(newMcpInstallCmd(e))
	return cmd
}

func runMcp(e *env) (err error) {
	var srv *mcpserver.Server
	a, err := e.openWatching()
	switch {
	case errors.Is(err, gitbug.ErrNotARepo):
		// A user-scope registration starts the server in every session's
		// folder; outside a repository it serves and refuses each call, so
		// the client does not show it as failed.
		srv = mcpserver.NewWithoutBoard(err, buildVersion())
	case err != nil:
		return err
	default:
		srv = mcpserver.New(a, buildVersion()).WithReopen(e.openWatching)
		defer func() {
			if cerr := srv.Close(); err == nil {
				err = cerr
			}
		}()
	}
	// A signal ends the server through ctx; a write in progress is held by
	// interrupt.Hold, and Server.Run returns only once it has finished.
	// CallerExits keeps the hold from ending the process itself, so that this
	// command reports the interrupt below.
	defer interrupt.CallerExits()()
	ctx, got, stop := mcpSignals()
	err = srv.Run(ctx, mcpTransport())
	stop()
	if sig := got(); sig != nil {
		return &exitStatusError{code: interrupt.ExitStatus(sig), err: errors.New("tasker: interrupted")}
	}
	return err
}
