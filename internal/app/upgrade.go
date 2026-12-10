package app

import "github.com/greendwin/tasker/internal/gitbug"

// Upgrade moves the repository containing dir onto the board. It opens the
// repository itself rather than through Open, which refuses the old refs an
// upgrade exists to deal with.
func Upgrade(dir string) (gitbug.UpgradeResult, error) {
	return gitbug.Upgrade(dir)
}
