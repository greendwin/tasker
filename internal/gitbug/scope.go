// This file holds the command scope: Begin and End bracket one user command,
// and End squashes the board commits the command wrote into one commit
// carrying the command's message, when nothing else got in between. Each
// write inside the scope still commits and moves refs/tasker/data at once, so
// a command that fails or is killed midway leaves its writes as they are.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/interrupt"
)

// ErrScopeOpen reports a Begin while a command scope is already open.
var ErrScopeOpen = errors.New("tasker: a command is already open")

// scope is one command's record of its board writes.
type scope struct {
	// who authors every commit of the command, read once at Begin.
	who    commitIdentity
	writes []scopeWrite
	// unsquashable keeps the command's commits separate whatever End is told.
	unsquashable bool
}

// scopeWrite is one board commit of the scope and the tip it was written on.
type scopeWrite struct{ parent, commit repository.Hash }

// readIdentity reads the author of board commits from the git config in
// effect in configDir, as it is now.
func readIdentity(configDir string) (commitIdentity, error) {
	cfg, err := loadConfig(configDir)
	if err != nil {
		return commitIdentity{}, err
	}
	return sanitizeIdentity(commitIdentity{
		Name:  cfg.Value("user.name", ""),
		Email: cfg.Value("user.email", ""),
	}), nil
}

// Begin opens a command scope, reading the author from git config for the
// whole command. It fails with ErrScopeOpen while another scope is open.
func (r *Repo) Begin() error {
	return r.board.begin()
}

// End closes the command scope. When ok, the scope was not marked
// unsquashable, and its writes are an unbroken chain still at the tip of the
// board, they are replaced by one commit carrying message. warning
// carries a failed garbage collection, which never fails the command. Without
// an open scope it does nothing.
func (r *Repo) End(message string, ok bool) (warning, err error) {
	wrote, err := r.board.end(context.Background(), message, ok)
	if wrote {
		if cerr := r.board.collect(); cerr != nil {
			warning = fmt.Errorf("tasker: collecting loose objects: %w", cerr)
		}
	}
	return warning, err
}

// Unsquashable marks the open command scope so that End keeps its commits
// separate. Without a scope it does nothing.
func (r *Repo) Unsquashable() {
	r.board.markUnsquashable()
}

// markUnsquashable marks the open scope, if any, under the storage lock.
func (s *boardStorage) markUnsquashable() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur != nil {
		s.cur.unsquashable = true
	}
}

func (s *boardStorage) begin() error {
	who, err := readIdentity(s.ref.configDir)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur != nil {
		return ErrScopeOpen
	}
	s.cur = &scope{who: who}
	return nil
}

// record adds w to cur if cur is still the open scope.
func (s *boardStorage) record(cur *scope, w scopeWrite) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == cur {
		cur.writes = append(cur.writes, w)
	}
}

// ScopeCommits is the board commits the scope closed last made, oldest first:
// the squash commit, or the scope's own writes. nil when it wrote nothing.
func (r *Repo) ScopeCommits() []string {
	r.board.mu.Lock()
	defer r.board.mu.Unlock()
	return slices.Clone(r.board.last)
}

// end closes the scope and squashes it when it can; wrote tells whether the
// scope wrote anything. The commits the scope made are kept for ScopeCommits.
func (s *boardStorage) end(ctx context.Context, message string, ok bool) (wrote bool, err error) {
	s.mu.Lock()
	cur := s.cur
	s.cur = nil
	if cur != nil {
		s.last, s.squashedFrom, s.squashedTo = nil, "", ""
	}
	s.mu.Unlock()
	if cur == nil || len(cur.writes) == 0 {
		return false, nil
	}
	s.setLast(cur.commits())
	return s.squash(ctx, cur, message, ok)
}

// commits are the hashes of the scope's writes, oldest first.
func (c *scope) commits() []string {
	hashes := make([]string, len(c.writes))
	for i, w := range c.writes {
		hashes[i] = w.commit.String()
	}
	return hashes
}

func (s *boardStorage) setLast(commits []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = commits
}

// Squashed is the tip that the scope closed last replaced with its squash
// commit, and that commit: they hold the same board, and nothing was written
// between them. Both are "" when there was no squash.
func (r *Repo) Squashed() (from, to string) {
	r.board.mu.Lock()
	defer r.board.mu.Unlock()
	return r.board.squashedFrom.String(), r.board.squashedTo.String()
}

func (s *boardStorage) setSquashed(from, to repository.Hash) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.squashedFrom, s.squashedTo = from, to
}

// squash replaces the writes of cur with one commit when it can, and then
// the commits of the scope are that one.
func (s *boardStorage) squash(ctx context.Context, cur *scope, message string, ok bool) (wrote bool, err error) {
	if !ok || cur.unsquashable {
		return true, nil
	}
	for i := 1; i < len(cur.writes); i++ {
		if cur.writes[i].parent != cur.writes[i-1].commit {
			return true, nil
		}
	}
	// Ctrl+C is held from here through the squash's ref move, so a squash
	// once begun is never cut off.
	defer interrupt.Hold()()
	last := cur.writes[len(cur.writes)-1].commit
	tip, tree, err := s.ref.tip(ctx)
	if err != nil {
		return true, err
	}
	if tip != last {
		return true, nil
	}
	if beforeSquash != nil {
		beforeSquash()
	}
	squash, err := s.ref.commit(ctx, tree, cur.writes[0].parent, message, cur.who)
	if err != nil {
		return true, err
	}
	// Another writer moving the ref since the tip was read keeps the
	// command's commits as they are, which is no failure.
	err = s.ref.move(ctx, last, squash)
	if err == nil {
		s.setLast([]string{squash.String()})
		s.setSquashed(last, squash)
	}
	if errors.Is(err, repository.ErrRefChanged) {
		return true, nil
	}
	return true, err
}

// beforeSquash, when set, is called by end just before it writes the squash
// commit. Tests only.
var beforeSquash func()
