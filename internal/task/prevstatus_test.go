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
