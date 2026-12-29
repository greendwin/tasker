package task

import (
	"errors"
	"fmt"
)

// Step is one command, to be reverted later.
type Step struct {
	Commits []string
	Subject string // first line of its commit message without "tasker: "
}

// Left is a task or category a revert left alone, and why.
type Left struct {
	ID, Reason string
	Category   bool // a category, not a task
}

// Reverted is what a revert did. There was nothing to take back only when all
// of it is empty: Instead alone says that a new task is still there, cancelled
// before the revert.
type Reverted struct {
	Written []string // tasks and categories changed, removed ones included, in step order
	Left    []Left   // at most one per task, its first reason
	Pulled  []*Task  // parents pulled back, as they read now
	// Instead is what was done to a new task or category in place of removing
	// it, now or before: "cancelled, " or "closed, " and why it was not
	// removed. "" when there is none.
	Instead string
}

// The reasons to leave something alone.
const (
	LeftChanged   = "changed since"
	LeftNoParent  = "the parent is gone"
	LeftStories   = "it has stories"
	LeftOpen      = "it has open subtasks"
	LeftNameTaken = "the name is taken"
)

// ErrMoreSubtasks is App.SetStatusesOver's refusal to carry along a subtask it
// was not told of.
var ErrMoreSubtasks = errors.New("tasker: the task has got more unfinished subtasks")

// OpenSubtasksError says that a revert would cancel a new task over this many
// open subtasks. App.Revert returns it wrapped together with ErrNeedsForce,
// before any write; called over that many, it cancels them too.
type OpenSubtasksError struct {
	Open int
	New  []string // the ids of the tasks the step created
}

func (e *OpenSubtasksError) Error() string {
	if e.Open == 1 {
		return "the new task has 1 unfinished subtask"
	}
	return fmt.Sprintf("the new task has %d unfinished subtasks", e.Open)
}
