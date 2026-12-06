package task

import "fmt"

// Status is one of tasker's five task states, derived from git-bug's
// open/closed state plus an optional t:status: label. See DeriveStatus.
type Status int

const (
	StatusPending Status = iota
	StatusInProgress
	StatusInReview
	StatusDone
	StatusCancelled
)

// String returns the spec's spelling for the status, matching the
// t:status: label value where one exists.
func (s Status) String() string {
	switch s {
	case StatusPending:
		return "pending"
	case StatusInProgress:
		return "in-progress"
	case StatusInReview:
		return "in-review"
	case StatusDone:
		return "done"
	case StatusCancelled:
		return "cancelled"
	default:
		return fmt.Sprintf("Status(%d)", int(s))
	}
}

// ParseStatus parses the spec's spelling of a status, the inverse of String.
func ParseStatus(s string) (Status, error) {
	switch s {
	case "pending":
		return StatusPending, nil
	case "in-progress":
		return StatusInProgress, nil
	case "in-review":
		return StatusInReview, nil
	case "done":
		return StatusDone, nil
	case "cancelled":
		return StatusCancelled, nil
	default:
		return 0, fmt.Errorf("task: unknown status %q", s)
	}
}

// Closed reports whether the status corresponds to a closed git-bug entity.
func (s Status) Closed() bool {
	return s == StatusDone || s == StatusCancelled
}

// DeriveStatus maps git-bug's open/closed state plus an optional
// t:status: label value to one of tasker's five statuses:
//
//	git-bug | t:status:     | tasker
//	open    | —             | pending
//	open    | in-progress   | in-progress
//	open    | in-review     | in-review
//	closed  | —             | done
//	closed  | cancelled     | cancelled
//
// closed always wins over a stale open-state label (a task closed while
// carrying a leftover "in-progress" label reads as done, not in-progress),
// and an unrecognised label value is ignored, degrading to pending or done.
func DeriveStatus(closed bool, statusLabel string) Status {
	if closed {
		if statusLabel == "cancelled" {
			return StatusCancelled
		}
		return StatusDone
	}
	switch statusLabel {
	case "in-progress":
		return StatusInProgress
	case "in-review":
		return StatusInReview
	default:
		return StatusPending
	}
}

// StatusLabel is the inverse of DeriveStatus: it returns the git-bug
// open/closed state and the t:status: label value (if any) for a status.
// label is "" for pending and done, which need no label.
func StatusLabel(s Status) (closed bool, label string) {
	switch s {
	case StatusInProgress:
		return false, "in-progress"
	case StatusInReview:
		return false, "in-review"
	case StatusDone:
		return true, ""
	case StatusCancelled:
		return true, "cancelled"
	default: // StatusPending
		return false, ""
	}
}

// Rank orders statuses by how far along the work is: pending and in-progress
// are 0, in-review is 1, done and cancelled are 2. A task is never ranked
// above the work beneath it.
func (s Status) Rank() int {
	switch s {
	case StatusInReview:
		return 1
	case StatusDone, StatusCancelled:
		return 2
	default:
		return 0
	}
}

// StatusLabelsExcept is every t:status: label tasker writes apart from keep,
// which is the removal list a transition hands to SetLabels. Deriving it from
// the statuses rather than spelling the values out again keeps it in step with
// StatusLabel.
func StatusLabelsExcept(keep string) []string {
	all := []Status{
		StatusPending, StatusInProgress, StatusInReview,
		StatusDone, StatusCancelled,
	}

	var out []string
	for _, s := range all {
		if _, label := StatusLabel(s); label != "" && label != keep {
			out = append(out, StatusPrefix+label)
		}
	}
	return out
}
