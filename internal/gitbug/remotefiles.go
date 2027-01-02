// This file asks a remote for its files, and deletes files there that no
// ticket names, for tasker cleanup.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// RemoteFiles is what a remote holds, from one listing. Remote is "" when
// there is none, or when it has neither a board nor files.
type RemoteFiles struct {
	Remote, Board string // Board is the commit of its board, "" for none
	Hashes        map[string]bool
}

// ListRemoteFiles asks the remote that Sync would use for its board and files.
func ListRemoteFiles(dir string, o SyncOptions) (rf RemoteFiles, err error) {
	err = withSyncer(dir, o, func(ctx context.Context, s *syncer) error {
		cfg, err := loadConfig(s.objs.dir)
		if err != nil {
			return err
		}
		s.remote, err = chooseRemote(cfg, o.Remote)
		var many *manyRemotesError
		switch {
		case errors.Is(err, ErrNoRemote):
			return nil
		case errors.As(err, &many):
			return fmt.Errorf("tasker: choose a remote with git config tasker.sync.remote: %s", many.remotes)
		case err != nil:
			return err
		}
		board, err := s.readRemoteFiles(ctx)
		if err != nil || board == "" && len(s.remoteFiles) == 0 {
			return err
		}
		files, err := s.withoutOthers(slices.Sorted(maps.Keys(s.remoteFiles)))
		if err != nil {
			return err
		}
		rf = RemoteFiles{Remote: s.remote, Board: board, Hashes: map[string]bool{}}
		for _, h := range files {
			rf.Hashes[h] = true
		}
		return nil
	})
	return rf, err
}

// DeleteRemoteFiles deletes files on the remote of rf, only while its board
// and the one here are both at rf.Board. moved is that the remote's was not;
// it is ErrBoardMoved when the one here was not. With no hashes it only looks
// at the boards. Files go by the hundred: deleted is those that went before
// it stopped, also beside moved or an error.
//
// git compares the remote's board with what the remote lists as a push starts.
// One that lands there after that may name a file again, so the board is looked
// at once more after the last push. The caller keeps its copies when it moved.
func DeleteRemoteFiles(dir string, rf RemoteFiles, hashes []string, o SyncOptions) (deleted []string, moved bool, err error) {
	err = withSyncer(dir, o, func(ctx context.Context, s *syncer) error {
		s.remote, s.remoteBoard = rf.Remote, repository.Hash(rf.Board)
		published := func() error {
			if here, err := s.boardPublished(ctx); err != nil {
				return err
			} else if !here {
				return ErrBoardMoved
			}
			return nil
		}
		if len(hashes) == 0 {
			current, err := s.listRemoteFiles(ctx)
			if err != nil {
				return err
			}
			moved = !current
			if moved {
				return nil
			}
			return published()
		}
		for chunk := range slices.Chunk(hashes, maxFileRefspecs) {
			// Right before the push: a ticket here may name one again.
			if err := published(); err != nil {
				return err
			}
			if s.hooks.deleting != nil {
				s.hooks.deleting()
			}
			if ctx.Err() != nil {
				return ErrSyncInterrupted
			}
			var own, others []string
			moved, own, others, err = s.deleteOnRemote(ctx, chunk)
			if err != nil {
				if ctx.Err() != nil {
					err = ErrSyncInterrupted
				}
				return fmt.Errorf("%w; %s may have deleted some of the files", err, s.remote)
			}
			var refused refusals
			refused.add(append(own, others...))
			if slices.ContainsFunc(refused.reasons, func(r string) bool { return strings.Contains(r, staleRef) }) {
				return fmt.Errorf("tasker: the files on %s changed meanwhile: run it again", s.remote)
			}
			if err := refused.err(s.remote + " refused to delete "); err != nil || moved {
				return err
			}
			deleted = append(deleted, chunk...)
		}
		current, err := s.listRemoteFiles(ctx)
		if err != nil {
			if ctx.Err() != nil {
				err = ErrSyncInterrupted
			}
			return fmt.Errorf("%w; the board on %s may have changed: run tasker sync first", err, s.remote)
		}
		moved = !current
		return nil
	})
	return deleted, moved, err
}

// withSyncer calls fn with a syncer that has no remote yet, and no board open.
func withSyncer(dir string, o SyncOptions, fn func(ctx context.Context, s *syncer) error) (err error) {
	objs, err := openObjects(dir, boardNamespace)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := objs.repo.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("tasker: closing %s: %w", objs.gitDir, cerr)
		}
	}()
	ctx := o.context()
	if err := fn(ctx, &syncer{objs: objs, io: o.netIO(objs.gitDir), progress: o.Progress, hooks: o.hooks}); err != nil {
		if ctx.Err() != nil && !errors.Is(err, ErrSyncInterrupted) {
			return ErrSyncInterrupted
		}
		return err
	}
	return nil
}
