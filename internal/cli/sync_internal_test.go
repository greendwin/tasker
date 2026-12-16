package cli

import (
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
)

// An identity-only change cannot be made through the CLI (every command that
// writes a task or category changes one), so the line is tested directly.
func TestMovedLineIdentityOnly(t *testing.T) {
	for _, c := range []struct {
		dir  gitbug.SyncDirection
		want string
	}{
		{gitbug.SyncSent, "Sent identity changes to origin."},
		{gitbug.SyncReceived, "Received identity changes from origin."},
	} {
		if got := movedLine(c.dir, "origin", true, nameChanged(nil, nil)); got != c.want {
			t.Errorf("movedLine = %q, want %q", got, c.want)
		}
	}
}
