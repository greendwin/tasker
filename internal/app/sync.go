package app

import (
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
)

// Sync brings the board of the repository containing dir and a remote's into
// line. Like Import it opens the repository itself rather than through Open:
// the sync moves the board ref under any open app. A merge of diverged boards
// is healed before it is pushed, unless o sets its own AfterMerge. Images go
// with the board, unless o sets its own ImageLives.
func Sync(dir string, o gitbug.SyncOptions) (gitbug.SyncResult, error) {
	if o.AfterMerge == nil {
		o.AfterMerge = func() error { return healBoard(dir) }
	}
	if o.ImageLives == nil {
		o.ImageLives = func(hashes []string) (map[string]task.ImageLife, error) { return imageLives(dir, hashes) }
	}
	return gitbug.Sync(dir, o)
}

// healBoard opens the app on dir, writes the board's repairs and closes it.
func healBoard(dir string) (err error) {
	a, err := Open(dir)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	_, err = a.Heal()
	return err
}

// imageLives opens the board on dir and says where each of the images stands. It
// needs no App: the answer comes from the repository alone.
func imageLives(dir string, hashes []string) (lives map[string]task.ImageLife, err error) {
	r, err := gitbug.Open(dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := r.Close(); cerr != nil && err == nil {
			lives, err = nil, cerr
		}
	}()
	return r.ImageLives(hashes, imageNow())
}

// Unsynced says what the board of the repository containing dir has that the
// last sync did not leave on remote ("" picks one as Sync does).
func Unsynced(dir, remote string) (gitbug.UnsyncedResult, error) {
	return gitbug.Unsynced(dir, remote)
}
