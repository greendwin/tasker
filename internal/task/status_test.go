package task

import "testing"

func TestDeriveStatus(t *testing.T) {
	cases := []struct {
		closed bool
		label  string
		want   Status
	}{
		{false, "", StatusPending},
		{false, "in-progress", StatusInProgress},
		{false, "in-review", StatusInReview},
		{true, "", StatusDone},
		{true, "cancelled", StatusCancelled},
		{true, "in-progress", StatusDone},  // closed wins; stale label ignored
		{false, "nonsense", StatusPending}, // unknown label ignored
	}

	for _, c := range cases {
		got := DeriveStatus(c.closed, c.label)
		if got != c.want {
			t.Errorf("DeriveStatus(%v, %q) = %v, want %v", c.closed, c.label, got, c.want)
		}
	}

	roundTrip := []Status{StatusPending, StatusInProgress, StatusInReview, StatusDone, StatusCancelled}
	for _, s := range roundTrip {
		closed, label := StatusLabel(s)
		if got := DeriveStatus(closed, label); got != s {
			t.Errorf("round-trip: StatusLabel(%v) = (%v, %q), DeriveStatus of that = %v, want %v", s, closed, label, got, s)
		}
	}
}

func TestStatusString(t *testing.T) {
	cases := []struct {
		s    Status
		want string
	}{
		{StatusPending, "pending"},
		{StatusInProgress, "in-progress"},
		{StatusInReview, "in-review"},
		{StatusDone, "done"},
		{StatusCancelled, "cancelled"},
	}
	for _, c := range cases {
		if got := c.s.String(); got != c.want {
			t.Errorf("Status(%d).String() = %q, want %q", c.s, got, c.want)
		}
	}
}

func TestParseStatus(t *testing.T) {
	cases := []struct {
		in   string
		want Status
	}{
		{"pending", StatusPending},
		{"in-progress", StatusInProgress},
		{"in-review", StatusInReview},
		{"done", StatusDone},
		{"cancelled", StatusCancelled},
	}
	for _, c := range cases {
		got, err := ParseStatus(c.in)
		if err != nil {
			t.Errorf("ParseStatus(%q) returned error: %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("ParseStatus(%q) = %v, want %v", c.in, got, c.want)
		}
	}

	if _, err := ParseStatus("nonsense"); err == nil {
		t.Errorf("ParseStatus(%q) expected an error", "nonsense")
	}
}

func TestStatusClosed(t *testing.T) {
	cases := []struct {
		s    Status
		want bool
	}{
		{StatusPending, false},
		{StatusInProgress, false},
		{StatusInReview, false},
		{StatusDone, true},
		{StatusCancelled, true},
	}
	for _, c := range cases {
		if got := c.s.Closed(); got != c.want {
			t.Errorf("Status(%v).Closed() = %v, want %v", c.s, got, c.want)
		}
	}
}
