package app

import "github.com/greendwin/tasker/internal/gitbug"

// Import brings the git-bug tickets of the repository containing dir onto
// its board, copying them or moving them as mode says. It opens the
// repository itself rather than through Open: it reads git-bug's refs.
func Import(dir string, mode gitbug.ImportMode) (gitbug.ImportResult, error) {
	return gitbug.Import(dir, mode)
}

// CountTickets counts the git-bug tickets an import would find: those under
// the local refs/bugs, those only fetched from a remote, and the local
// identities.
func CountTickets(dir string) (local, trackingOnly, identities int, err error) {
	return gitbug.CountTickets(dir)
}
