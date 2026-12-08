package render

import (
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// The count is what the filter decides, not the number of filed stories:
// a closed story under the stub is hidden, so expanding shows one.
func TestExpandCountUnderAStub(t *testing.T) {
	const stub = "a1b2c3d4e5f60000000000000000000000000001"
	snaps := []task.Snapshot{
		{ID: "s1", Title: "Open", Labels: []string{task.OrdPrefix + "a", task.CatPrefix + stub}},
		{ID: "s2", Title: "Closed", Closed: true, Labels: []string{task.OrdPrefix + "b", task.CatPrefix + stub}},
	}
	b := task.NewBoardWith(snaps, []task.Unreadable{{ID: stub, Newer: true}})
	if got := len(b.FiledUnder[stub]); got != 2 {
		t.Fatalf("fixture: %d stories filed, want 2", got)
	}
	open := func(t *task.Task) bool { return !t.Status.Closed() }
	if got := expandCount(b, b.Tasks[stub], nil, open); got != 1 {
		t.Errorf("expandCount = %d, want 1 (the closed story is filtered out)", got)
	}
}
