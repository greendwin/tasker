package task

import "time"

// StatusStep is one operation that touched a task's status: an open/close
// (State) or a change of its t:status: labels, with the state after it.
type StatusStep struct {
	State  bool   // an open/close; false for a label change
	Closed bool   // closed after the operation
	Label  string // t:status: value held after it, without the prefix; "" for none
	Author string // the author's identity id
	At     time.Time
}

// statusPairWindow is how soon after a label change an open/close by the
// same author must follow to count as one status write. A state step stamped
// before the label change never pairs.
const statusPairWindow = 2 * time.Second

// PrevStatus derives the status a task held before its current one from its
// status steps, oldest first. It is StatusPending when there is none.
func PrevStatus(steps []StatusStep) Status {
	seq := []Status{StatusPending}
	for i, s := range steps {
		if !s.State && i+1 < len(steps) {
			n := steps[i+1]
			if d := n.At.Sub(s.At); n.State && n.Author == s.Author && d >= 0 && d <= statusPairWindow {
				continue // the label half of a write whose state step follows
			}
		}
		st := DeriveStatus(s.Closed, s.Label)
		if st != seq[len(seq)-1] {
			seq = append(seq, st)
		}
	}
	if len(seq) < 2 {
		return StatusPending
	}
	return seq[len(seq)-2]
}
