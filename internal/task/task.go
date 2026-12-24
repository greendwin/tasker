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
	// PrevStatus is the status before the current one; StatusPending if none.
	PrevStatus Status
	ParentID   string
	Ord        string
	// Cat is the raw t:cat: label value (what writes remove); CatID is the
	// effective category id the story is drawn under, "" if uncategorized.
	Cat       string
	CatID     string
	Labels    []string
	From      string // old .tasker/ id, from t:from:; "" for tasks not imported
	Comments  []Comment
	CreatedAt time.Time
	// Unreadable is set on a stub: an entity this build cannot read. nil on
	// every readable task.
	Unreadable *Unreadable
}
