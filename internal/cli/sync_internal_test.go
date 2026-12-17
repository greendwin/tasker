package cli

import (
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
)

// A change that names no task or category cannot be made through the CLI
// (every command that writes a task or category changes one), so the line is
// tested directly.
func TestMovedLineNothingNamed(t *testing.T) {
	for _, c := range []struct {
		dir  gitbug.SyncDirection
		want string
	}{
		{gitbug.SyncSent, "Sent board changes to origin."},
		{gitbug.SyncReceived, "Received board changes from origin."},
	} {
		if got := movedLine(c.dir, "origin", true, nameChanged(nil, nil)); got != c.want {
			t.Errorf("movedLine = %q, want %q", got, c.want)
		}
	}
}

func TestChangedNamesSummary(t *testing.T) {
	for _, c := range []struct {
		n    changedNames
		want string
	}{
		{changedNames{named: []string{"a"}}, "1 task"},
		{changedNames{named: []string{"a"}, unreadable: 1, categories: 1},
			"2 tasks (1 this tasker cannot read) and 1 category"},
		{changedNames{unreadable: 2}, "2 tasks this tasker cannot read"},
		{changedNames{categories: 2}, "2 categories"},
		{changedNames{named: []string{"a", "b"}, categories: 1}, "2 tasks and 1 category"},
		{changedNames{}, "no tasks"},
	} {
		if got := c.n.summary(); got != c.want {
			t.Errorf("summary(%+v) = %q, want %q", c.n, got, c.want)
		}
	}
}
