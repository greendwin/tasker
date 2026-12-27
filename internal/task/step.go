package task

// Step is one command, to be reverted later.
type Step struct {
	Commits []string
	Subject string // first line of its commit message without "tasker: "
}

// Left is a task or category a revert left alone, and why.
type Left struct{ ID, Reason string }

// Reverted is what a revert did.
type Reverted struct {
	Written []string // tasks and categories changed, removed ones included, in step order
	Left    []Left   // at most one per task, its first reason
	Pulled  []*Task  // parents pulled back, as they read now
	Instead string   // what was done to a new task in place of removing it, or ""
}

// The reasons to leave something alone.
const (
	LeftChanged   = "changed since"
	LeftNoParent  = "the parent is gone"
	LeftStories   = "it has stories"
	LeftOpen      = "it has open subtasks"
	LeftNameTaken = "the name is taken"
)
