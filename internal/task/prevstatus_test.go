package task

import (
	"testing"
	"time"
)

var prevEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func label(l string, at int) StatusStep {
	return StatusStep{Label: l, Author: "me", At: prevEpoch.Add(time.Duration(at) * time.Second)}
}

func state(closed bool, l string, at int) StatusStep {
	return StatusStep{State: true, Closed: closed, Label: l, Author: "me", At: prevEpoch.Add(time.Duration(at) * time.Second)}
}

func TestPrevStatus(t *testing.T) {
	t.Parallel()
	other := state(true, "", 10)
	other.Author = "you"
	cases := []struct {
		name  string
		steps []StatusStep
		want  Status
	}{
		{"in progress then done in one write", []StatusStep{label("in-progress", 0), label("", 10), state(true, "", 10)}, StatusInProgress},
		{"review then cancelled", []StatusStep{label("in-review", 0), label("cancelled", 10), state(true, "cancelled", 11)}, StatusInReview},
		{"cancelled then pending", []StatusStep{label("cancelled", 0), state(true, "cancelled", 0), label("", 10), state(false, "", 10)}, StatusCancelled},
		{"reset and done 3s apart", []StatusStep{label("in-progress", 0), label("", 10), state(true, "", 13)}, StatusPending},
		{"same pair by different authors", []StatusStep{label("in-progress", 0), label("", 10), other}, StatusPending},
		{"created in progress", []StatusStep{label("in-progress", 0)}, StatusPending},
		{"no steps", nil, StatusPending},
		{"repeated statuses collapse", []StatusStep{label("in-review", 0), state(false, "in-review", 5), state(true, "in-review", 9)}, StatusInReview},
	}
	for _, c := range cases {
		if got := PrevStatus(c.steps); got != c.want {
			t.Errorf("%s: PrevStatus = %v, want %v", c.name, got, c.want)
		}
	}
}

// A label change pairs with the state step that follows within 0..2s: exactly
// 2s pairs, a nanosecond more does not, and neither does a state step stamped
// before the label change.
func TestPrevStatusPairWindow(t *testing.T) {
	t.Parallel()
	at := func(s StatusStep, d time.Duration) StatusStep {
		s.At = prevEpoch.Add(10*time.Second + d)
		return s
	}
	steps := func(gap time.Duration) []StatusStep {
		return []StatusStep{label("in-progress", 0), at(label("", 0), 0), at(state(true, "", 0), gap)}
	}
	cases := []struct {
		name string
		gap  time.Duration
		want Status
	}{
		{"same instant", 0, StatusInProgress},
		{"exactly 2s", 2 * time.Second, StatusInProgress},
		{"just over 2s", 2*time.Second + time.Nanosecond, StatusPending},
		{"state step a second earlier", -time.Second, StatusPending},
	}
	for _, c := range cases {
		if got := PrevStatus(steps(c.gap)); got != c.want {
			t.Errorf("%s: PrevStatus = %v, want %v", c.name, got, c.want)
		}
	}
}

// NewBoardWith wires a snapshot's StatusSteps into Task.PrevStatus.
func TestNewBoardWithWiresPrevStatus(t *testing.T) {
	t.Parallel()
	b := NewBoardWith([]Snapshot{{
		ID: "a", Title: "t", Closed: true,
		Labels:      []string{AliasPrefix + "a1", OrdPrefix + "a"},
		StatusSteps: []StatusStep{label("in-review", 0), label("", 10), state(true, "", 10)},
	}, {
		ID: "b", Title: "u",
		Labels: []string{AliasPrefix + "b1", OrdPrefix + "b"},
	}}, nil)
	if got := b.Tasks["a"].PrevStatus; got != StatusInReview {
		t.Errorf("PrevStatus = %v, want %v", got, StatusInReview)
	}
	if got := b.Tasks["b"].PrevStatus; got != StatusPending {
		t.Errorf("PrevStatus without steps = %v, want pending", got)
	}
}
