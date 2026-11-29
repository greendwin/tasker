package task

import "time"

// Task is a Snapshot combined with its parsed t: label fields, ready for
// the hierarchy that Board builds around it.
type Task struct {
	ID          string
	Alias       string
	Title       string
	Description string
	Status      Status
	ParentID    string
	Ord         string
	Cat         string
	Labels      []string
	Comments    []Comment
	CreatedAt   time.Time
}
