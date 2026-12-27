package app

import "github.com/greendwin/tasker/internal/task"

// Journal is what changed on the board, newest first, as q selects it.
func (a *App) Journal(q task.JournalQuery) ([]task.JournalEntry, error) { return a.repo.Journal(q) }
