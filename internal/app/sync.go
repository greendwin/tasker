package app

import "github.com/greendwin/tasker/internal/gitbug"

// Sync brings the board of the repository containing dir and a remote's into
// line. Like Import it opens the repository itself rather than through Open:
// the sync moves the board ref under any open app. A merge of diverged boards
// is healed before it is pushed, unless o sets its own AfterMerge.
func Sync(dir string, o gitbug.SyncOptions) (gitbug.SyncResult, error) {
	if o.AfterMerge == nil {
		o.AfterMerge = func() error { return healBoard(dir) }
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

// Unsynced says what the board of the repository containing dir has that the
// last sync did not leave on remote ("" picks one as Sync does).
func Unsynced(dir, remote string) (gitbug.UnsyncedResult, error) {
	return gitbug.Unsynced(dir, remote)
}
