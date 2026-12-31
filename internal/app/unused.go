package app

import (
	"errors"
	"fmt"
	"slices"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// errAskRemote is PlanCleanup's answer to a choice of files that no ticket
// names, or that are not known here, while it does not know the remote's.
var errAskRemote = errors.New("tasker: the remote was not asked for its files")

// PlanCleanupAsking is PlanCleanup that asks the remote when c needs it. open
// opens the App of dir for each read alone: no board is open meanwhile.
func PlanCleanupAsking(dir string, open func() (*App, error), c task.CleanupChoice, o gitbug.SyncOptions) (p task.CleanupPlan, err error) {
	plan := func(remote *gitbug.RemoteFiles) error {
		return withOpened(open, func(a *App) (err error) {
			p, err = a.PlanCleanup(c, remote)
			return err
		})
	}
	if err := plan(nil); !errors.Is(err, errAskRemote) {
		return p, err
	}
	remote, err := gitbug.ListRemoteFiles(dir, o)
	if errors.Is(err, gitbug.ErrSyncInterrupted) {
		return p, err
	}
	if err != nil {
		return p, fmt.Errorf("tasker: run tasker sync first: %w; nothing was cleaned up", readBackCause{err})
	}
	return p, plan(&remote)
}

func withOpened(open func() (*App, error), fn func(*App) error) (err error) {
	a, err := open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()
	return fn(a)
}

// unusedFiles is the files here and on the remote that no ticket names.
func unusedFiles(n namedFiles, use gitbug.DiskUse, remote gitbug.RemoteFiles) []string {
	var out []string
	for hash := range use.Files {
		if !n.names(hash) {
			out = append(out, hash)
		}
	}
	for hash := range remote.Hashes {
		if _, here := use.Files[hash]; !here && !n.names(hash) {
			out = append(out, hash)
		}
	}
	return out
}

// planUnused adds hashes, files that no ticket of the loaded board names, to
// p. The remote's board must be the loaded one: a file that was only taken off
// a ticket here may still be on one there.
func (a *App) planUnused(p *task.CleanupPlan, hashes []string, use gitbug.DiskUse, remote gitbug.RemoteFiles) error {
	if remote.Remote != "" && (a.tip == "" || a.tip != remote.Board) {
		return fmt.Errorf("tasker: the board here is not the same as on %s: run tasker sync first; nothing was cleaned up", remote.Remote)
	}
	if len(hashes) == 0 {
		return nil
	}
	if a.tip == "" {
		return errors.New("tasker: there is no board here to say which files are in use; nothing was cleaned up")
	}
	p.Remote, p.Board = remote.Remote, a.tip
	past, err := a.repo.FileHistory(hashes)
	if err != nil {
		return err
	}
	slices.Sort(hashes)
	for _, hash := range hashes {
		last, named := past[hash]
		known := named && !last.Added.IsZero()
		// One that no commit named stays there: another clone sends its files
		// before the board that names them.
		f := task.CleanupFile{Hash: hash, Size: -1, Remote: named && remote.Hashes[hash]}
		if known {
			f.Name, f.Type, f.Size = last.Name, FileType(last), int64(last.Bytes)
		}
		if size, here := use.Files[hash]; here {
			f.Size, f.Here = size, true
		}
		if p.Choice.Types != nil && !(known && slices.Contains(p.Choice.Types, f.Type)) {
			if !known {
				p.Skipped.Nameless++
			}
			continue
		}
		if remote.Hashes[hash] && !named {
			if !f.Here && len(p.Choice.Hashes) > 0 {
				return fmt.Errorf("tasker: file %s stays on %s: no commit of the board names it, and another clone may be about to send the board that does", hash[:7], remote.Remote)
			}
			p.Kept = append(p.Kept, hash)
		}
		if f.Here || f.Remote {
			p.Unused = append(p.Unused, f)
		}
	}
	largestFirst(p.Unused)
	return nil
}

// UnusedGone is what DeleteUnused did with files of a plan.
type UnusedGone struct {
	Remote, Here []task.CleanupFile // deleted there and here
	// Left is those that stay here, as a ticket names them again.
	Left []task.CleanupFile
}

// DeleteUnused deletes p.Unused on the remote and then here. On the remote
// they go only while both boards are the one p was made by, and else nothing
// is deleted anywhere. Here they go by the board as it is then. An error says
// what was deleted before it. open is as in PlanCleanupAsking.
func DeleteUnused(dir string, open func() (*App, error), p task.CleanupPlan, o gitbug.SyncOptions) (gone UnusedGone, err error) {
	if p.Remote != "" {
		var hashes []string
		for _, f := range p.Unused {
			if f.Remote {
				hashes = append(hashes, f.Hash)
			}
		}
		deleted, moved, err := gitbug.DeleteRemoteFiles(dir, gitbug.RemoteFiles{Remote: p.Remote, Board: p.Board}, hashes, o)
		for _, f := range p.Unused {
			if slices.Contains(deleted, f.Hash) {
				gone.Remote = append(gone.Remote, f)
			}
		}
		if moved {
			err = fmt.Errorf("tasker: the board on %s changed meanwhile: run tasker sync first", p.Remote)
		} else if errors.Is(err, gitbug.ErrBoardMoved) {
			err = errors.New("tasker: the board here changed meanwhile: run tasker sync first")
		}
		if err != nil {
			return gone, notDeletedHere(err, p.Remote, gone.Remote)
		}
	}
	err = withOpened(open, func(a *App) (err error) {
		gone.Here, gone.Left, err = a.dropUnused(p)
		return err
	})
	if err != nil && len(gone.Here) == 0 {
		return gone, notDeletedHere(err, p.Remote, gone.Remote)
	}
	return gone, err
}

// notDeletedHere is err with what became of the files.
func notDeletedHere(err error, remote string, there []task.CleanupFile) error {
	if len(there) == 0 {
		return fmt.Errorf("%w; nothing was deleted here", err)
	}
	verb := "were"
	if len(there) == 1 {
		verb = "was"
	}
	// A rerun plans from the boards as they are: it works when the board here is
	// the one on the remote.
	return fmt.Errorf("%w; %s %s deleted on %s, but nothing here: run tasker cleanup --unused again to finish (it needs the same board here as on %s: run tasker sync first if it says they differ)",
		err, render.FileCount(len(there)), verb, remote, remote)
}

// dropUnused deletes the refs here of p.Unused, but for those that a ticket
// names by now. When the board moves, it is read and decided by again.
func (a *App) dropUnused(p task.CleanupPlan) (dropped, left []task.CleanupFile, err error) {
	defer a.RefreshFiles()
	for try := 1; ; try++ {
		if stubs := a.board.Stubs(); len(stubs) > 0 {
			return nil, nil, fmt.Errorf("%w, and might name any file", &task.UnreadableError{Task: stubs[0]})
		}
		n := a.namedFiles()
		var hashes []string
		dropped, left = nil, nil
		for _, f := range p.Unused {
			switch {
			case !f.Here:
			case n.names(f.Hash):
				left = append(left, f)
			default:
				hashes, dropped = append(hashes, f.Hash), append(dropped, f)
			}
		}
		if a.cleanupWrite != nil {
			a.cleanupWrite()
		}
		err := a.repo.DropFiles(hashes, a.tip)
		if err == nil {
			return dropped, left, nil
		}
		if !errors.Is(err, gitbug.ErrBoardMoved) {
			return nil, nil, err
		}
		if try == maxCleanupReads {
			return nil, nil, errBoardBusy
		}
		if err := a.Reload(); err != nil {
			return nil, nil, err
		}
	}
}
