package app

import "github.com/greendwin/tasker/internal/gitbug"

// Sync brings the board of the repository containing dir and a remote's into
// line. Like Import it opens the repository itself rather than through Open:
// the sync moves the board ref under any open app.
func Sync(dir string, o gitbug.SyncOptions) (gitbug.SyncResult, error) {
	return gitbug.Sync(dir, o)
}
