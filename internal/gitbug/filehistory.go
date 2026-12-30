// This file reads from a ticket's history what cleaning up its files needs.
package gitbug

import (
	"context"
	"fmt"
	"time"

	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"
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
// closing of a closed ticket counts too: two clones may each have closed it.
func (t *replayedTask) closedAt() (at time.Time, ok bool) {
	if !t.states[len(t.states)-1].Status.Closed() {
		return time.Time{}, false
	}
	for i, op := range t.ops {
		before, after := t.states[i].Status, t.states[i+1].Status
		set, _ := op.(*bug.SetStatusOperation)
		again := set != nil && set.Status == common.ClosedStatus
		if !after.Closed() || before == after && !again {
			continue
		}
		if !ok || op.Time().After(at) {
			at, ok = op.Time(), true
		}
	}
	return at, ok
}
