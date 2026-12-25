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
	// reopen, when set (WithReopen), opens the board afresh: the cache under
	// a follows other processes' writes only asynchronously, so a moved tip
	// is loaded by reopening.
	reopen func() (*app.App, error)
	// tip is the board ref's commit as of the last load or the server's own
	// last write; a call that finds the ref elsewhere loads the board first.
	tip string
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
	// A tip that cannot be read stays "": the first call then loads.
	s.tip, _ = a.BoardTip()
	s.registerRead()
	s.registerWrite()
	s.registerOrganize()
	return s
}

// WithReopen has the server load a moved board tip by opening the board
// with open, closing the app it replaces. The server then owns its app:
// Close it with the server's Close, not the app New was given.
func (s *Server) WithReopen(open func() (*app.App, error)) *Server {
	s.reopen = open
	return s
}

// Close closes the app the server holds now; nil for a server without a
// board.
func (s *Server) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.a == nil {
		return nil
	}
	return s.a.Close()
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
// board since the last call is loaded first: the board ref is read on every
// call, so a write made just before it is seen even when the watcher has not
// reported it yet. Every tool handler goes through it.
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
	// Without reopen the tip is not compared: a reload right after the move
	// could read a cache that has not followed it yet, so only the watcher's
	// signal (sent once the cache has) tells.
	moved := false
	if s.reopen != nil {
		tip, err := s.a.BoardTip()
		if err != nil {
			return err
		}
		moved = tip != s.tip
	}
	switch {
	case moved:
		if err := s.reopenBoard(); err != nil {
			return err
		}
		s.stale = false
	case s.stale:
		// The watcher saw a change the tip does not show: one that landed
		// while the last call ran, after its tip was recorded.
		if err := s.reload(); err != nil {
			return err
		}
		s.stale = false
	}
	err := refusal(fn(s.a))
	// Record the tip after the call's own writes, which the app has already
	// read back, so they do not cost the next call a load.
	if now, terr := s.a.BoardTip(); terr == nil {
		s.tip = now
	}
	return err
}

// reopenBoard opens the board afresh, since the cache may not have followed
// a moved tip yet. The tip it records is read before the open, so a write
// landing during it only costs the next call another open. A failed open
// keeps the old app and tip, and the next call tries again.
func (s *Server) reopenBoard() error {
	tip, err := s.a.BoardTip()
	if err != nil {
		return err
	}
	a, err := s.reopen()
	if err != nil {
		return err
	}
	_ = s.a.Close()
	s.a, s.reload, s.tip = a, a.Reload, tip
	return nil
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
	// BackInReview is those of Affected that a close returned to review
	// rather than closed.
	BackInReview []string `json:"back_in_review,omitempty"`
	// Reclaimed names the closed task a create took its alias from.
	Reclaimed string `json:"reclaimed,omitempty"`
}

// mutation is the result for t, with the other tasks the call changed.
func mutation(t *task.Task, affected []*task.Task) Mutation {
	m := Mutation{ID: t.ID, Alias: t.Alias, Status: t.Status.String()}
	for _, a := range affected {
		m.Affected = append(m.Affected, taskRef(a))
	}
	return m
}
