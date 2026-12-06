package app

import "github.com/greendwin/tasker/internal/task"

// SetRemoveForTest wraps how Delete removes one task from the repository, so
// a test can make a removal fail part-way through a run: f is called for
// each removal with the repository's own removal as next. Tests only: nil
// restores the repository's own removal.
func (a *App) SetRemoveForTest(f func(id string, next func(string) error) error) {
	if f == nil {
		a.remove = nil
		return
	}
	a.remove = func(id string) error { return f(id, a.repo.Remove) }
}

// SetWriteForTest wraps each status write SetStatuses makes, so a test can
// make a write fail part-way through a command: f is called for each write
// with the task, the status it is moving to, and the write itself as next.
// Tests only: nil restores the plain write.
func (a *App) SetWriteForTest(f func(id string, to task.Status, next func() error) error) {
	a.writeHook = f
}
