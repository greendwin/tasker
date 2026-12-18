// Package mcpserver serves tasker's board to an agent over MCP: one board
// stays open for the server's lifetime, and every tool call runs on it one at
// a time.
package mcpserver

import (
	"context"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
)

// Server is the MCP server over one open app.
type Server struct {
	srv *mcp.Server
	// mu serialises tool calls: the app and its board are not safe for
	// concurrent use.
	mu sync.Mutex
	a  *app.App
	// stale is set when another process changed the board and cleared once
	// a Reload has seen it, so a failed Reload is retried by the next call.
	stale bool
	// reload is a.Reload; a field so a test can make it fail.
	reload func() error
}

// New builds the server over a, which must watch the board (app.OpenWatching)
// for the server to see other processes' writes. It registers every tool.
func New(a *app.App, version string) *Server {
	s := &Server{
		a:      a,
		reload: a.Reload,
		srv:    mcp.NewServer(&mcp.Implementation{Name: "tasker", Version: version}, nil),
	}
	s.registerRead()
	s.registerWrite()
	s.registerOrganize()
	return s
}

// Run serves over t until the transport closes or ctx ends. It returns only
// once a tool call still running has finished, so a write is never cut off by
// the caller closing the app.
func (s *Server) Run(ctx context.Context, t mcp.Transport) error {
	err := s.srv.Run(ctx, t)
	// Taking the lock waits for the call in flight.
	s.mu.Lock()
	s.mu.Unlock()
	return err
}

// do runs fn on the app under the lock. A change another process made to the
// board since the last call is loaded first. Every tool handler goes through
// it.
func (s *Server) do(fn func(a *app.App) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.a.Changed():
		s.stale = true
	default:
	}
	if s.stale {
		if err := s.reload(); err != nil {
			return err
		}
		s.stale = false
	}
	return fn(s.a)
}

// textResult is a tool result of one text block.
func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// Mutation is the result of a tool that changed a task.
type Mutation struct {
	ID     string `json:"id"`
	Alias  string `json:"alias"`
	Status string `json:"status"`
	// Affected is every other task whose status the call changed, as alias/id.
	Affected []string `json:"affected,omitempty"`
}

// mutation is the result for t, with the other tasks the call changed.
func mutation(t *task.Task, affected []*task.Task) Mutation {
	m := Mutation{ID: t.ID, Alias: t.Alias, Status: t.Status.String()}
	for _, a := range affected {
		m.Affected = append(m.Affected, taskRef(a))
	}
	return m
}
