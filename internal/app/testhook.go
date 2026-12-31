package app

import (
	"time"

	"github.com/greendwin/tasker/internal/task"
)

// SetRemoveForTest wraps how Delete and Revert remove one task from the
// repository, so a test can make a removal fail part-way through a run: f is
// called for each removal with the repository's own removal as next. Tests
// only: nil restores the repository's own removal.
func (a *App) SetRemoveForTest(f func(id string, next func(string) error) error) {
	a.remove = f
}

// SetWriteForTest wraps each status write SetStatuses makes, so a test can
// make a write fail part-way through a command: f is called for each write
// with the task, the status it is moving to, and the write itself as next.
// Tests only: nil restores the plain write.
func (a *App) SetWriteForTest(f func(id string, to task.Status, next func() error) error) {
	a.writeHook = f
}

// SetPlaceForTest wraps each placement write, so a test can make one fail
// after the pull-back before it landed: a move's SetLabels, each of an
// order's and a revert's Restore are called with the task's id, a create's
// Create with "". Tests only: nil restores the plain write.
func (a *App) SetPlaceForTest(f func(id string, next func() error) error) {
	a.placeHook = f
}

// SetReloadForTest wraps every reload a command makes after its writes, so a
// test can make it fail once everything landed. Tests only: nil restores the
// plain reload.
func (a *App) SetReloadForTest(f func(next func() error) error) {
	a.reloadHook = f
}

// SetFileLabelsForTest wraps the label write of an attach or a replace, so a
// test can act between the storing of the files and that write. Tests only:
// nil restores the plain write.
func (a *App) SetFileLabelsForTest(f func(next func() error) error) {
	a.fileLabelsHook = f
}

// SetFileNowForTest sets the clock for files to now. Tests only.
func (a *App) SetFileNowForTest(now time.Time) {
	a.fileNow = func() time.Time { return now }
}

// SetCleanupScanForTest sets f to run in CleanupReport after the files held
// here were read and before the board is, so a test can change the repository
// there. Tests only: nil removes it.
func (a *App) SetCleanupScanForTest(f func()) { a.cleanupScan = f }

// SetCleanupWriteForTest sets f to run in Cleanup after the tickets were
// checked and before the marks are written. Tests only: nil removes it.
func (a *App) SetCleanupWriteForTest(f func()) { a.cleanupWrite = f }

// SetCloseForTest wraps Close, so a test can make it fail. Tests only.
func (a *App) SetCloseForTest(f func(next func() error) error) { a.closeHook = f }

// SetClosedAtForTest replaces how PlanCleanup and Cleanup learn when a ticket
// was closed. Tests only: nil restores the ticket's own history.
func (a *App) SetClosedAtForTest(f func(id string) (at time.Time, ok bool, err error)) {
	a.closedAt = f
}
