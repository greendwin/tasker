// This file reads from a ticket's history what cleaning up its files needs.
package gitbug

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"

	"github.com/greendwin/tasker/internal/task"
)

// ClosedAt is when the ticket was last made done or cancelled, by the clock of
// whoever did it; ok is false when it is open, or when no such change is found.
func (r *Repo) ClosedAt(id string) (at time.Time, ok bool, err error) {
	j, err := r.newJournalReader(context.Background())
	if err != nil {
		return time.Time{}, false, err
	}
	t := j.task(id)
	if t == nil {
		return time.Time{}, false, fmt.Errorf("tasker: the history of task %s cannot be read", id)
	}
	at, ok = t.closedAt()
	return at, ok, nil
}

// closedAt is ClosedAt. The latest time counts, whatever the order of the
// changes: clocks disagree, and too late a time only keeps a file longer. A
// closing or cancelling of a closed ticket counts too: two clones may each have
// done it.
func (t *replayedTask) closedAt() (at time.Time, ok bool) {
	if !t.states[len(t.states)-1].Status.Closed() {
		return time.Time{}, false
	}
	cancelled := task.StatusPrefix + task.StatusCancelled.String()
	for i, op := range t.ops {
		before, after := t.states[i].Status, t.states[i+1].Status
		again := false
		switch o := op.(type) {
		case *bug.SetStatusOperation:
			again = o.Status == common.ClosedStatus
		case *bug.LabelChangeOperation:
			again = slices.ContainsFunc(o.Added, func(l common.Label) bool { return l.String() == cancelled })
		}
		if !after.Closed() || before == after && !again {
			continue
		}
		if !ok || op.Time().After(at) {
			at, ok = op.Time(), true
		}
	}
	return at, ok
}
