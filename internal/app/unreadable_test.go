package app_test

import (
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestReloadBuildsStubs(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("board storage only")
	}
	dir := testrepo.New(t)
	var parent, child string
	withApp(t, dir, func(a *app.App) {
		parent = mustCreate(t, a, "Parent", "")
		child = mustCreate(t, a, "Child", parent)
	})
	testrepo.MakeNewer(t, dir, parent)

	b := boardOf(t, dir)
	stub := b.Tasks[parent]
	if stub == nil || stub.Unreadable == nil || !stub.Unreadable.Newer {
		t.Fatalf("parent = %+v, want a newer stub", stub)
	}
	kids := b.Children[parent]
	if len(kids) != 1 || kids[0].ID != child {
		t.Errorf("children of the stub = %v, want [%s]", kids, child)
	}
	if b.Tasks[child].ParentID != parent {
		t.Errorf("child's parent = %q, want %q", b.Tasks[child].ParentID, parent)
	}
}
