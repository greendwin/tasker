// Package mcpserver serves tasker's board to an agent over MCP: one board
// stays open for the server's lifetime, and every tool call runs on it one at
// a time.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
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
	// openErr, when set, is why there is no board: a is nil and every call
	// is refused with it.
	openErr error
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

// NewWithoutBoard builds a server for a place where the board could not be
// opened, such as a folder outside any git repository: it offers every tool
// and refuses each call with err.
func NewWithoutBoard(err error, version string) *Server {
	s := &Server{
		openErr: err,
		srv:     mcp.NewServer(&mcp.Implementation{Name: "tasker", Version: version}, nil),
	}
	s.registerRead()
	s.registerWrite()
	s.registerOrganize()
	return s
}

// Run serves over t until the transport closes or ctx ends. The SDK's
// connection Close already waits for the calls in flight, so a write is not
// cut off by the caller closing the app; taking the lock afterwards is
// insurance that holds even if a handler outlives it.
func (s *Server) Run(ctx context.Context, t mcp.Transport) error {
	err := s.srv.Run(ctx, t)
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
	if s.openErr != nil {
		return s.openErr
	}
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
	return refusal(fn(s.a))
}

// refusal words err for an agent. The CLI's refusals name flags (--desc,
// --title, --front) that no tool has, so those are mapped here to the tools'
// own parameters; every other error passes through as tasker says it.
func refusal(err error) error {
	var anchor *app.AnchorIsMovingError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, app.ErrNothingToEdit):
		return errors.New("tasker: nothing to edit: pass title or description")
	case errors.Is(err, app.ErrUnsafeDescription):
		return errors.New("tasker: description must be printable text")
	case errors.Is(err, app.ErrNothingToOrder):
		return errors.New("tasker: name the anchor and at least one task to place after it")
	case errors.As(err, &anchor):
		return fmt.Errorf("tasker: %s is the anchor; name a different sibling to group it after", anchor.Anchor.ID)
	}
	return err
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
