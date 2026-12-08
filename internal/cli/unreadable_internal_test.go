package cli

import (
	"bytes"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/testrepo"
)

// TestNoUnreadableWarningsAfterTheTUI: the TUI's status bar already showed the
// unreadable tasks, so warnUnreadable stays silent once the TUI ran, whether
// it returned cleanly or with an error.
func TestNoUnreadableWarningsAfterTheTUI(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("newer entities exist on the board storage only")
	}
	dir := testrepo.New(t)
	id := seedApp(t, dir, func(a *app.App) string { return mustCreate(t, a, "Story P", "").ID })
	testrepo.MakeNewer(t, dir, id)

	var errOut bytes.Buffer
	e := &env{dir: dir, stdout: &bytes.Buffer{}, stderr: &errOut, colorMode: "never"}
	a, err := e.open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	e.warnUnreadable()
	if errOut.Len() == 0 {
		t.Fatal("control: warnUnreadable printed nothing before the TUI ran")
	}
	errOut.Reset()

	e.tuiRan = true
	e.warnUnreadable()
	if errOut.Len() != 0 {
		t.Errorf("warned after the TUI: %q", errOut.String())
	}
}
