package gitbug

import (
	"testing"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestSnapshotStatusSteps(t *testing.T) {
	t.Parallel()

	r, err := Open(testrepo.New(t))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer r.Close()

	id, err := r.Create("A task", "", nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(r.SetLabels(id, []string{"t:status:in-progress"}, nil))
	must(r.SetLabels(id, []string{"aaa"}, nil))
	must(r.SetLabels(id, nil, []string{"t:status:in-progress"}))
	must(r.SetClosed(id, true))

	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatalf("Snapshots: %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("got %d snapshots, want 1", len(snaps))
	}
	got := snaps[0].StatusSteps
	want := []task.StatusStep{
		{State: false, Label: "in-progress"},
		{State: false, Label: ""},
		{State: true, Closed: true, Label: ""},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d steps %+v, want %d", len(got), got, len(want))
	}
	for i, w := range want {
		g := got[i]
		if g.State != w.State || g.Closed != w.Closed || g.Label != w.Label {
			t.Errorf("step %d = %+v, want %+v", i, g, w)
		}
		if g.Author == "" || g.At.IsZero() {
			t.Errorf("step %d lacks author or time: %+v", i, g)
		}
		if g.Author != got[0].Author {
			t.Errorf("step %d author %q differs from %q", i, g.Author, got[0].Author)
		}
	}
}
