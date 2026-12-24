// Package task holds the storage-independent model every other package reads.
// It deliberately imports nothing beyond the standard library: no package here
// may know that tasks happen to be stored as git-bug entities.
package task

import "time"

// Snapshot is the compiled state of a single task.
type Snapshot struct {
	// ID is the full entity identifier of the task.
	ID string
	// Title is the one-line summary of the task.
	Title string
	// Closed reports whether the task has been closed.
	Closed bool
	// Labels are the raw label strings carried by the task, in the order the
	// task's operation log last added them: the entity's linearised
	// operation order, which the storage derives from the operations'
	// Lamport clocks and is therefore the same on every machine reading the
	// same history. A label removed and added again sits where its latest
	// addition put it. That order is what makes the spec's "higher Lamport
	// clock wins" readable from a snapshot: when the same reserved field
	// appears twice, the later one is the one that won.
	Labels []string
	// Description is the message of the create operation. It is never
	// repeated in Comments.
	Description string
	// Comments are the messages added after creation, oldest first.
	Comments []Comment
	// CreatedAt is the creation time of the task.
	CreatedAt time.Time
	// StatusSteps are the operations that touched the task's status, oldest
	// first. See PrevStatus.
	StatusSteps []StatusStep
}

// Comment is a single message added to a task after its creation.
type Comment struct {
	// Author is the display name of the person who wrote the comment.
	Author string
	// Body is the comment text.
	Body string
	// At is the time the comment was written.
	At time.Time
}
