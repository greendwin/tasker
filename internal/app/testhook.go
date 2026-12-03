package app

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
